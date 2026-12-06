// Command lifecycleverify is a temporary dev-stack verification harness for
// TASK-32.9. It derives AdoptionFacts from a real Forgejo draft merge request
// and exercises the store's adoption path against a scratch database, leaving
// the dev database and the merge request untouched.
package main

import (
	"context"
	"flag"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"minas-tirith/internal/provider"
	"minas-tirith/internal/worker/lifecycle"
)

func main() {
	adminDSN := flag.String("dsn", "", "admin Postgres DSN")
	baseURL := flag.String("base-url", "http://localhost:3000", "Forgejo base URL")
	token := flag.String("token", "", "Forgejo token")
	repo := flag.String("repo", "root/Odin", "repository full name")
	number := flag.Int64("mr", 7, "merge request number")
	headSHA := flag.String("head-sha", "", "merge request head commit SHA")
	handoffID := flag.Int64("handoff", 0, "hand-off comment id")
	answerID := flag.Int64("answer", 0, "refiner answer comment id")
	flag.Parse()

	if err := run(*adminDSN, *baseURL, *token, *repo, *number, *headSHA, *handoffID, *answerID); err != nil {
		fmt.Fprintln(os.Stderr, "lifecycleverify:", err)
		os.Exit(1)
	}
}

func run(dsn, baseURL, token, repo string, number int64, headSHA string, handoffID, answerID int64) error {
	ctx := context.Background()
	client, err := provider.NewForgejoClient(baseURL, token)
	if err != nil {
		return err
	}
	mr, err := client.GetMergeRequest(ctx, repo, number)
	if err != nil {
		return fmt.Errorf("get mr: %w", err)
	}
	comments, err := client.ListMergeRequestComments(ctx, repo, number)
	if err != nil {
		return fmt.Errorf("list comments: %w", err)
	}

	taskID := taskIDFromTitle(mr.Title)
	taskPath := taskPathFromDescription(mr.Description)
	if taskID == "" || taskPath == "" {
		return fmt.Errorf("derive task: id=%q path=%q", taskID, taskPath)
	}
	marker := fmt.Sprintf("refinement-agent response to comment %d", handoffID)
	var response *provider.Comment
	for i := range comments {
		if comments[i].ID == answerID {
			response = &comments[i]
			break
		}
	}
	if response == nil || !strings.Contains(response.Body, marker) {
		return fmt.Errorf("answer comment %d is not a response to hand-off %d", answerID, handoffID)
	}

	facts := lifecycle.AdoptionFacts{
		Key: lifecycle.Key{
			Provider:        "forgejo",
			Repository:      repo,
			ImplementBranch: mr.Head,
		},
		TaskID:                 taskID,
		TaskPath:               taskPath,
		BaseBranch:             mr.Base,
		MRNumber:               mr.Number,
		MRURL:                  mr.URL,
		WorkCommits:            []string{headSHA},
		HandOffCommentID:       handoffID,
		HandOffRound:           1,
		RefinerAnswerCommit:    headSHA,
		RefinerAnswerCommentID: answerID,
		At:                     time.Now().UTC(),
	}
	want, err := facts.State()
	if err != nil {
		return fmt.Errorf("derive state: %w", err)
	}
	fmt.Printf("derived facts: repo=%s mr=!%d branch=%s task=%s path=%s base=%s handoff=%d answer=%d(%s) work=%v\n",
		repo, number, mr.Head, taskID, taskPath, mr.Base, handoffID, answerID, headSHA, facts.WorkCommits)
	fmt.Printf("derived state: status=%s task_commit=%s\n", want.Status, want.TaskCommit)

	name := fmt.Sprintf("lifecycle_verify_%d", time.Now().UnixNano())
	db, err := createScratch(ctx, dsn, name)
	if err != nil {
		return err
	}
	defer func() {
		db.Close()
		dropScratch(context.Background(), dsn, name)
	}()
	if err := lifecycle.Migrate(ctx, db); err != nil {
		return fmt.Errorf("migrate scratch: %w", err)
	}
	store := lifecycle.NewStore(db)

	noop := lifecycle.Transition{To: want.Status, At: time.Now().UTC()}
	first, err := store.AdoptAndRecord(ctx, lifecycle.Adoption{Facts: facts, Transition: noop})
	if err != nil {
		return fmt.Errorf("first adopt: %w", err)
	}
	second, err := store.AdoptAndRecord(ctx, lifecycle.Adoption{Facts: facts, Transition: noop})
	if err != nil {
		return fmt.Errorf("second adopt: %w", err)
	}
	read, err := store.Read(ctx, want.Key())
	if err != nil {
		return fmt.Errorf("read adopted: %w", err)
	}
	if first.Key() != want.Key() || first.Status != want.Status || first.MRNumber != want.MRNumber {
		return fmt.Errorf("first adopt mismatch: %+v", first)
	}
	// Postgres stores timestamptz at microsecond precision, so compare the
	// read-back at that precision: a replayed adoption must not advance the
	// update time at all.
	if second.Status != first.Status || !second.UpdatedAt.Equal(first.UpdatedAt.Truncate(time.Microsecond)) || second.MRNumber != first.MRNumber {
		return fmt.Errorf("second adopt is not a no-op: first=%+v second=%+v", first, second)
	}
	if read.Status != first.Status || read.MRNumber != first.MRNumber || read.TaskCommit != first.TaskCommit {
		return fmt.Errorf("read mismatch: %+v", read)
	}

	var implementations, transitions int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM implementations").Scan(&implementations); err != nil {
		return err
	}
	if err := db.QueryRow(ctx, "SELECT count(*) FROM lifecycle_transitions").Scan(&transitions); err != nil {
		return err
	}
	fmt.Printf("adoption deterministic: status=%s task_commit=%s mr=!%d rows=%d audit_rows=%d\n",
		read.Status, read.TaskCommit, read.MRNumber, implementations, transitions)
	return nil
}

var titleTaskID = regexp.MustCompile(`TASK-\d+`)

func taskIDFromTitle(title string) string { return titleTaskID.FindString(title) }

var taskPathPattern = regexp.MustCompile("`(backlog/tasks/[^`]+\\.md)`")

func taskPathFromDescription(description string) string {
	m := taskPathPattern.FindStringSubmatch(description)
	if len(m) < 2 {
		return ""
	}
	return m[1]
}

func createScratch(ctx context.Context, adminDSN, name string) (*pgxpool.Pool, error) {
	admin, err := pgx.Connect(ctx, adminDSN)
	if err != nil {
		return nil, err
	}
	ident := pgx.Identifier{name}.Sanitize()
	_, err = admin.Exec(ctx, "CREATE DATABASE "+ident)
	_ = admin.Close(ctx)
	if err != nil {
		return nil, err
	}
	dsn, err := swapDatabase(adminDSN, name)
	if err != nil {
		return nil, err
	}
	return pgxpool.New(ctx, dsn)
}

func dropScratch(ctx context.Context, adminDSN, name string) {
	admin, err := pgx.Connect(ctx, adminDSN)
	if err != nil {
		return
	}
	defer admin.Close(ctx)
	_, _ = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)")
}

func swapDatabase(dsn, name string) (string, error) {
	u, err := url.Parse(dsn)
	if err != nil {
		return "", err
	}
	u.Path = "/" + name
	return u.String(), nil
}
