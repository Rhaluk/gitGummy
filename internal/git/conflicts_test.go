package git

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// errString wraps a message into an error for classification tests.
func errString(msg string) error { return errors.New(msg) }

// gitRun runs git in dir and fails the test unless the exit code matches
// expectFail; it returns the combined output.
func gitRun(t *testing.T, dir string, expectFail bool, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if (err != nil) != expectFail {
		t.Fatalf("git %v: err=%v output=%s", args, err, out)
	}
	return string(out)
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// conflictRepo builds a repository whose main and feature branches both change
// name (from base), then merges them so name ends up as a UU text conflict.
func conflictRepo(t *testing.T, name, base, ours, theirs string) string {
	t.Helper()
	dir := t.TempDir()
	gitRun(t, dir, false, "init", "-b", "main")
	gitRun(t, dir, false, "config", "user.name", "Test")
	gitRun(t, dir, false, "config", "user.email", "test@example.com")
	writeFile(t, filepath.Join(dir, name), base)
	gitRun(t, dir, false, "add", ".")
	gitRun(t, dir, false, "commit", "-m", "base")
	gitRun(t, dir, false, "checkout", "-b", "feature")
	writeFile(t, filepath.Join(dir, name), theirs)
	gitRun(t, dir, false, "commit", "-am", "feature change")
	gitRun(t, dir, false, "checkout", "main")
	writeFile(t, filepath.Join(dir, name), ours)
	gitRun(t, dir, false, "commit", "-am", "main change")
	gitRun(t, dir, true, "merge", "feature") // stops on the conflict
	return dir
}

func TestIsUnmergedPair(t *testing.T) {
	merged := []struct{ x, y byte }{
		{'U', 'U'}, {'A', 'A'}, {'D', 'D'}, {'A', 'U'}, {'U', 'A'}, {'D', 'U'}, {'U', 'D'},
	}
	for _, c := range merged {
		if !isUnmergedPair(c.x, c.y) {
			t.Errorf("isUnmergedPair(%q, %q) = false, want true", c.x, c.y)
		}
	}
	plain := []struct{ x, y byte }{
		{'M', 'M'}, {'M', ' '}, {' ', 'M'}, {'?', '?'}, {'A', ' '}, {'D', ' '}, {'R', ' '},
	}
	for _, c := range plain {
		if isUnmergedPair(c.x, c.y) {
			t.Errorf("isUnmergedPair(%q, %q) = true, want false", c.x, c.y)
		}
	}
}

func TestConflictStateTextConflict(t *testing.T) {
	dir := conflictRepo(t, "f.txt", "base\n", "main version\n", "feature version\n")

	st, err := GetWorkingStatus(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st.Total != 1 || st.Conflicted != 1 || st.Staged != 0 || st.Unstaged != 0 {
		t.Fatalf("status counts: %+v", st)
	}
	if st.Operation != OperationMerge {
		t.Fatalf("operation = %q, want %q", st.Operation, OperationMerge)
	}
	if len(st.Files) != 1 || st.Files[0].Index != "U" || st.Files[0].Worktree != "U" {
		t.Fatalf("status files: %+v", st.Files)
	}

	state, err := GetConflictState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if state.Operation != OperationMerge {
		t.Fatalf("state operation = %q", state.Operation)
	}
	if state.OursLabel != "HEAD (main)" {
		t.Fatalf("ours label = %q", state.OursLabel)
	}
	if !strings.Contains(state.TheirsLabel, "feature (") {
		t.Fatalf("theirs label = %q, want it to name the feature branch", state.TheirsLabel)
	}
	if !strings.Contains(state.DefaultMessage, "feature") {
		t.Fatalf("default message = %q, want it to mention the merged branch", state.DefaultMessage)
	}
	if len(state.Files) != 1 {
		t.Fatalf("state files: %+v", state.Files)
	}
	f := state.Files[0]
	if f.Path != "f.txt" || f.Code != "UU" || f.ConflictKind != "both_modified" {
		t.Fatalf("conflict file: %+v", f)
	}
	if f.IsBinary || f.AssetCategory != "text" {
		t.Fatalf("text file classified as %+v", f)
	}
	if f.MarkerCount != 1 {
		t.Fatalf("marker count = %d, want 1", f.MarkerCount)
	}
	if !f.BaseExists || !f.OursExists || !f.TheirsExists {
		t.Fatalf("sides missing: %+v", f)
	}
	if f.BaseSize != int64(len("base\n")) || f.OursSize != int64(len("main version\n")) || f.TheirsSize != int64(len("feature version\n")) {
		t.Fatalf("sizes: %+v", f)
	}

	detail, err := GetConflictFileDetail(dir, "f.txt")
	if err != nil {
		t.Fatal(err)
	}
	if detail.OursContent != "main version\n" || detail.TheirsContent != "feature version\n" {
		t.Fatalf("contents: ours=%q theirs=%q", detail.OursContent, detail.TheirsContent)
	}
	if detail.BaseContent != "base\n" {
		t.Fatalf("base content = %q", detail.BaseContent)
	}
	if !strings.Contains(detail.WorktreeContent, conflictMarker) {
		t.Fatalf("worktree content lacks markers: %q", detail.WorktreeContent)
	}
	if detail.TooLargeText {
		t.Fatal("small text flagged too large")
	}
	if !strings.Contains(detail.UnifiedDiff, "main version") {
		t.Fatalf("diff lacks ours side: %q", detail.UnifiedDiff)
	}
	if detail.OursMeta.Subject != "main change" || detail.OursMeta.Author == "" || detail.OursMeta.Timestamp == 0 {
		t.Fatalf("ours meta: %+v", detail.OursMeta)
	}
	if detail.TheirsMeta.Subject != "feature change" {
		t.Fatalf("theirs meta: %+v", detail.TheirsMeta)
	}
}

func TestResolveConflictSideAndCompleteMerge(t *testing.T) {
	dir := conflictRepo(t, "f.txt", "base\n", "main version\n", "feature version\n")

	if err := ResolveConflictSide(dir, "f.txt", "ours"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "f.txt"))
	if err != nil || string(data) != "main version\n" {
		t.Fatalf("after resolve ours: %q, err %v", data, err)
	}
	// Already-resolved file can still be inspected and switched to the other side.
	resolvedDetail, err := GetConflictFileDetail(dir, "f.txt")
	if err != nil {
		t.Fatalf("GetConflictFileDetail after resolve: %v", err)
	}
	if resolvedDetail.OursContent != "main version\n" || resolvedDetail.TheirsContent != "feature version\n" {
		t.Fatalf("resolved detail contents: ours=%q theirs=%q", resolvedDetail.OursContent, resolvedDetail.TheirsContent)
	}
	if err := ResolveConflictSide(dir, "f.txt", "theirs"); err != nil {
		t.Fatalf("switch resolved side to theirs: %v", err)
	}
	if err := ResolveConflictSide(dir, "f.txt", "ours"); err != nil {
		t.Fatalf("switch resolved side back to ours: %v", err)
	}
	st, err := GetWorkingStatus(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st.Conflicted != 0 || st.Operation != OperationMerge {
		t.Fatalf("after resolve: %+v", st)
	}

	// With every conflict resolved the state still reports the operation but
	// no files, which is what enables the Complete Merge buttons.
	state, err := GetConflictState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if state.Operation != OperationMerge || len(state.Files) != 0 {
		t.Fatalf("state after resolve: %+v", state)
	}

	if _, err := CompleteMerge(dir, "Merge completed"); err != nil {
		t.Fatal(err)
	}
	subject := strings.TrimSpace(gitRun(t, dir, false, "log", "-1", "--format=%s"))
	if subject != "Merge completed" {
		t.Fatalf("merge commit subject = %q", subject)
	}
	parents := strings.Fields(gitRun(t, dir, false, "rev-list", "--parents", "-1", "HEAD"))
	if len(parents) != 3 {
		t.Fatalf("merge commit parents = %v, want 2", parents[1:])
	}
	st, err = GetWorkingStatus(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st.Total != 0 || st.Operation != OperationNone {
		t.Fatalf("after complete: %+v", st)
	}
}

func TestSaveConflictResolution(t *testing.T) {
	dir := conflictRepo(t, "f.txt", "base\n", "main version\n", "feature version\n")

	if err := SaveConflictResolution(dir, "f.txt", "resolved by hand\n"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "f.txt"))
	if err != nil || string(data) != "resolved by hand\n" {
		t.Fatalf("after save: %q, err %v", data, err)
	}
	st, err := GetWorkingStatus(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st.Conflicted != 0 || st.Staged != 1 {
		t.Fatalf("after save: %+v", st)
	}

	// An empty message completes the merge with MERGE_MSG.
	if _, err := CompleteMerge(dir, ""); err != nil {
		t.Fatal(err)
	}
	subject := strings.TrimSpace(gitRun(t, dir, false, "log", "-1", "--format=%s"))
	if !strings.Contains(subject, "feature") {
		t.Fatalf("merge commit subject = %q, want it to mention the merged branch", subject)
	}
}

func TestCompleteMergeRejectsUnresolvedAndAbortMerge(t *testing.T) {
	dir := conflictRepo(t, "f.txt", "base\n", "main version\n", "feature version\n")

	if _, err := CompleteMerge(dir, "x"); err == nil || !strings.Contains(err.Error(), "1 conflict file still unresolved") {
		t.Fatalf("complete with unresolved conflict: err %v", err)
	}

	if err := AbortMerge(dir); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "f.txt"))
	if err != nil || string(data) != "main version\n" {
		t.Fatalf("after abort: %q, err %v", data, err)
	}
	st, err := GetWorkingStatus(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st.Total != 0 || st.Operation != OperationNone {
		t.Fatalf("after abort: %+v", st)
	}
	if err := AbortMerge(dir); err == nil {
		t.Fatal("abort without an operation should fail")
	}
}

func TestConflictPathValidation(t *testing.T) {
	dir := conflictRepo(t, "f.txt", "base\n", "main version\n", "feature version\n")

	if err := ResolveConflictSide(dir, "../outside.txt", "ours"); err == nil {
		t.Fatal("escaping path must be rejected")
	}
	if err := SaveConflictResolution(dir, "/etc/hosts", "x"); err == nil {
		t.Fatal("absolute path must be rejected")
	}
	if _, err := GetConflictFileDetail(dir, "not-conflicted.txt"); err == nil {
		t.Fatal("detail of a non-conflicted file must fail")
	}
}

func TestBinaryConflictSizesAndSideChoice(t *testing.T) {
	dir := t.TempDir()
	gitRun(t, dir, false, "init", "-b", "main")
	gitRun(t, dir, false, "config", "user.name", "Test")
	gitRun(t, dir, false, "config", "user.email", "test@example.com")

	base := bytes.Repeat([]byte{0x00, 0x01, 0x02}, 30) // 90 bytes
	ours := bytes.Repeat([]byte{0x00, 0x03}, 75)       // 150 bytes
	theirs := bytes.Repeat([]byte{0x00, 0x04}, 100)    // 200 bytes

	write := func(name string, b []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("scene.blend", base)
	gitRun(t, dir, false, "add", ".")
	gitRun(t, dir, false, "commit", "-m", "base")
	gitRun(t, dir, false, "checkout", "-b", "feature")
	write("scene.blend", theirs)
	gitRun(t, dir, false, "commit", "-am", "feature")
	gitRun(t, dir, false, "checkout", "main")
	write("scene.blend", ours)
	gitRun(t, dir, false, "commit", "-am", "main")
	gitRun(t, dir, true, "merge", "feature")

	state, err := GetConflictState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Files) != 1 {
		t.Fatalf("state files: %+v", state.Files)
	}
	f := state.Files[0]
	if !f.IsBinary || f.AssetCategory != "3d" {
		t.Fatalf("binary classification: %+v", f)
	}
	if f.BaseSize != int64(len(base)) || f.OursSize != int64(len(ours)) || f.TheirsSize != int64(len(theirs)) {
		t.Fatalf("sizes: base=%d ours=%d theirs=%d", f.BaseSize, f.OursSize, f.TheirsSize)
	}
	if f.MarkerCount != 0 {
		t.Fatalf("binary marker count = %d, want 0", f.MarkerCount)
	}

	detail, err := GetConflictFileDetail(dir, "scene.blend")
	if err != nil {
		t.Fatal(err)
	}
	if detail.OursContent != "" || detail.TheirsContent != "" || detail.BaseContent != "" || detail.WorktreeContent != "" {
		t.Fatal("binary file must not carry text content")
	}
	if detail.OursMeta.Subject != "main" || detail.TheirsMeta.Subject != "feature" {
		t.Fatalf("side metas: ours=%+v theirs=%+v", detail.OursMeta, detail.TheirsMeta)
	}

	if err := ResolveConflictSide(dir, "scene.blend", "theirs"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "scene.blend"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, theirs) {
		t.Fatalf("resolved content = %d bytes, want theirs (%d bytes)", len(data), len(theirs))
	}
	if _, err := CompleteMerge(dir, ""); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteModifyConflicts(t *testing.T) {
	// DU: the current branch deleted the file, the incoming branch modified it.
	dir := t.TempDir()
	gitRun(t, dir, false, "init", "-b", "main")
	gitRun(t, dir, false, "config", "user.name", "Test")
	gitRun(t, dir, false, "config", "user.email", "test@example.com")
	writeFile(t, filepath.Join(dir, "f.txt"), "base\n")
	gitRun(t, dir, false, "add", ".")
	gitRun(t, dir, false, "commit", "-m", "base")
	gitRun(t, dir, false, "checkout", "-b", "feature")
	writeFile(t, filepath.Join(dir, "f.txt"), "feature version\n")
	gitRun(t, dir, false, "commit", "-am", "feature")
	gitRun(t, dir, false, "checkout", "main")
	gitRun(t, dir, false, "rm", "-q", "f.txt")
	gitRun(t, dir, false, "commit", "-am", "delete locally")
	gitRun(t, dir, true, "merge", "feature")

	state, err := GetConflictState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Files) != 1 {
		t.Fatalf("state files: %+v", state.Files)
	}
	f := state.Files[0]
	if f.Code != "DU" || f.ConflictKind != "deleted_by_us" {
		t.Fatalf("expected DU/deleted_by_us, got %+v", f)
	}
	if f.OursExists || !f.TheirsExists || !f.BaseExists {
		t.Fatalf("side existence: %+v", f)
	}
	// Choosing the deleted side stages the deletion instead of checking out.
	if err := ResolveConflictSide(dir, "f.txt", "ours"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "f.txt")); !os.IsNotExist(err) {
		t.Fatalf("file should be gone after choosing the deleted side: %v", err)
	}
	if _, err := CompleteMerge(dir, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "f.txt")); !os.IsNotExist(err) {
		t.Fatal("merge commit must keep the file deleted")
	}

	// UD: the incoming branch deleted the file, the current branch modified it.
	dir2 := t.TempDir()
	gitRun(t, dir2, false, "init", "-b", "main")
	gitRun(t, dir2, false, "config", "user.name", "Test")
	gitRun(t, dir2, false, "config", "user.email", "test@example.com")
	writeFile(t, filepath.Join(dir2, "f.txt"), "base\n")
	gitRun(t, dir2, false, "add", ".")
	gitRun(t, dir2, false, "commit", "-m", "base")
	gitRun(t, dir2, false, "checkout", "-b", "feature")
	gitRun(t, dir2, false, "rm", "-q", "f.txt")
	gitRun(t, dir2, false, "commit", "-am", "delete remotely")
	gitRun(t, dir2, false, "checkout", "main")
	writeFile(t, filepath.Join(dir2, "f.txt"), "main version\n")
	gitRun(t, dir2, false, "commit", "-am", "main")
	gitRun(t, dir2, true, "merge", "feature")

	state, err = GetConflictState(dir2)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Files) != 1 {
		t.Fatalf("state files: %+v", state.Files)
	}
	f = state.Files[0]
	if f.Code != "UD" || f.ConflictKind != "deleted_by_them" {
		t.Fatalf("expected UD/deleted_by_them, got %+v", f)
	}
	if !f.OursExists || f.TheirsExists {
		t.Fatalf("side existence: %+v", f)
	}
	if err := ResolveConflictSide(dir2, "f.txt", "theirs"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir2, "f.txt")); !os.IsNotExist(err) {
		t.Fatalf("file should be gone after choosing the deleted side: %v", err)
	}
	if _, err := CompleteMerge(dir2, ""); err != nil {
		t.Fatal(err)
	}
}

func TestRebaseConflictComplete(t *testing.T) {
	dir := t.TempDir()
	gitRun(t, dir, false, "init", "-b", "main")
	gitRun(t, dir, false, "config", "user.name", "Test")
	gitRun(t, dir, false, "config", "user.email", "test@example.com")
	writeFile(t, filepath.Join(dir, "f.txt"), "base\n")
	gitRun(t, dir, false, "add", ".")
	gitRun(t, dir, false, "commit", "-m", "base")
	gitRun(t, dir, false, "checkout", "-b", "feature")
	writeFile(t, filepath.Join(dir, "f.txt"), "feature version\n")
	gitRun(t, dir, false, "commit", "-am", "feature change")
	gitRun(t, dir, false, "checkout", "main")
	writeFile(t, filepath.Join(dir, "f.txt"), "main version\n")
	gitRun(t, dir, false, "commit", "-am", "main change")
	gitRun(t, dir, false, "checkout", "feature")
	gitRun(t, dir, true, "rebase", "main")

	st, err := GetWorkingStatus(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st.Operation != OperationRebase || st.Conflicted != 1 {
		t.Fatalf("rebase status: %+v", st)
	}
	state, err := GetConflictState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if state.Operation != OperationRebase {
		t.Fatalf("rebase state: %+v", state)
	}

	// During a rebase "theirs" is the patch being replayed (the feature side).
	if err := ResolveConflictSide(dir, "f.txt", "theirs"); err != nil {
		t.Fatal(err)
	}
	if _, err := CompleteMerge(dir, ""); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "f.txt"))
	if err != nil || string(data) != "feature version\n" {
		t.Fatalf("after rebase: %q, err %v", data, err)
	}
	subject := strings.TrimSpace(gitRun(t, dir, false, "log", "-1", "--format=%s"))
	if subject != "feature change" {
		t.Fatalf("rebased commit subject = %q", subject)
	}
	st, err = GetWorkingStatus(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st.Total != 0 || st.Operation != OperationNone {
		t.Fatalf("after rebase complete: %+v", st)
	}
}

func TestCherryPickConflictComplete(t *testing.T) {
	dir := t.TempDir()
	gitRun(t, dir, false, "init", "-b", "main")
	gitRun(t, dir, false, "config", "user.name", "Test")
	gitRun(t, dir, false, "config", "user.email", "test@example.com")
	writeFile(t, filepath.Join(dir, "f.txt"), "base\n")
	gitRun(t, dir, false, "add", ".")
	gitRun(t, dir, false, "commit", "-m", "base")
	gitRun(t, dir, false, "checkout", "-b", "feat")
	writeFile(t, filepath.Join(dir, "f.txt"), "feature version\n")
	gitRun(t, dir, false, "commit", "-am", "feature change")
	gitRun(t, dir, false, "checkout", "main")
	writeFile(t, filepath.Join(dir, "f.txt"), "main version\n")
	gitRun(t, dir, false, "commit", "-am", "main change")
	gitRun(t, dir, true, "cherry-pick", "feat")

	state, err := GetConflictState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if state.Operation != OperationCherryPick {
		t.Fatalf("cherry-pick state: %+v", state)
	}
	if len(state.Files) != 1 || state.Files[0].Code != "UU" {
		t.Fatalf("cherry-pick files: %+v", state.Files)
	}

	// Taking the incoming (picked) side leaves a real change to commit.
	if err := ResolveConflictSide(dir, "f.txt", "theirs"); err != nil {
		t.Fatal(err)
	}
	out, err := CompleteMerge(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "skipped") {
		t.Fatalf("non-empty resolution must not be skipped: %q", out)
	}
	subject := strings.TrimSpace(gitRun(t, dir, false, "log", "-1", "--format=%s"))
	if subject != "feature change" {
		t.Fatalf("cherry-picked commit subject = %q", subject)
	}
	data, err := os.ReadFile(filepath.Join(dir, "f.txt"))
	if err != nil || string(data) != "feature version\n" {
		t.Fatalf("after cherry-pick: %q, err %v", data, err)
	}
	st, err := GetWorkingStatus(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st.Total != 0 || st.Operation != OperationNone {
		t.Fatalf("after cherry-pick complete: %+v", st)
	}
}

func TestCherryPickEmptyResolutionSkips(t *testing.T) {
	dir := t.TempDir()
	gitRun(t, dir, false, "init", "-b", "main")
	gitRun(t, dir, false, "config", "user.name", "Test")
	gitRun(t, dir, false, "config", "user.email", "test@example.com")
	writeFile(t, filepath.Join(dir, "f.txt"), "base\n")
	gitRun(t, dir, false, "add", ".")
	gitRun(t, dir, false, "commit", "-m", "base")
	gitRun(t, dir, false, "checkout", "-b", "feat")
	writeFile(t, filepath.Join(dir, "f.txt"), "feature version\n")
	gitRun(t, dir, false, "commit", "-am", "feature change")
	gitRun(t, dir, false, "checkout", "main")
	writeFile(t, filepath.Join(dir, "f.txt"), "main version\n")
	gitRun(t, dir, false, "commit", "-am", "main change")
	gitRun(t, dir, true, "cherry-pick", "feat")

	// Keeping the local side everywhere leaves the pick empty; git refuses
	// --continue, so CompleteMerge skips the empty pick instead.
	if err := ResolveConflictSide(dir, "f.txt", "ours"); err != nil {
		t.Fatal(err)
	}
	out, err := CompleteMerge(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "skipped") {
		t.Fatalf("empty resolution should be skipped, got %q", out)
	}
	subject := strings.TrimSpace(gitRun(t, dir, false, "log", "-1", "--format=%s"))
	if subject != "main change" {
		t.Fatalf("empty pick must not create a commit, HEAD = %q", subject)
	}
	st, err := GetWorkingStatus(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st.Total != 0 || st.Operation != OperationNone {
		t.Fatalf("after skip: %+v", st)
	}
}

func TestStashPopConflictIsUnmerged(t *testing.T) {
	dir := t.TempDir()
	gitRun(t, dir, false, "init", "-b", "main")
	gitRun(t, dir, false, "config", "user.name", "Test")
	gitRun(t, dir, false, "config", "user.email", "test@example.com")
	writeFile(t, filepath.Join(dir, "f.txt"), "v1\n")
	gitRun(t, dir, false, "add", ".")
	gitRun(t, dir, false, "commit", "-m", "base")
	writeFile(t, filepath.Join(dir, "f.txt"), "v2-stash\n")
	gitRun(t, dir, false, "stash", "push", "-m", "s")
	writeFile(t, filepath.Join(dir, "f.txt"), "v3-main\n")
	gitRun(t, dir, false, "commit", "-am", "v3")
	gitRun(t, dir, true, "stash", "pop")

	st, err := GetWorkingStatus(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st.Conflicted != 1 || st.Operation != OperationUnmerged {
		t.Fatalf("stash pop status: %+v", st)
	}
	state, err := GetConflictState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if state.Operation != OperationUnmerged || state.TheirsLabel != "stashed changes" {
		t.Fatalf("stash pop state: %+v", state)
	}
	if err := ResolveConflictSide(dir, "f.txt", "ours"); err != nil {
		t.Fatal(err)
	}
	// A stash pop has no merge to complete; the user commits normally.
	if _, err := CompleteMerge(dir, ""); err == nil {
		t.Fatal("complete without an operation must fail")
	}
	if err := AbortMerge(dir); err == nil {
		t.Fatal("abort without an operation must fail")
	}
}

func TestConflictStateWithoutOperation(t *testing.T) {
	dir := t.TempDir()
	gitRun(t, dir, false, "init", "-b", "main")
	gitRun(t, dir, false, "config", "user.name", "Test")
	gitRun(t, dir, false, "config", "user.email", "test@example.com")
	writeFile(t, filepath.Join(dir, "f.txt"), "base\n")
	gitRun(t, dir, false, "add", ".")
	gitRun(t, dir, false, "commit", "-m", "base")

	state, err := GetConflictState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if state.Operation != OperationNone || len(state.Files) != 0 {
		t.Fatalf("clean state: %+v", state)
	}
}

func TestPullRetriesNoRebaseOnDivergence(t *testing.T) {
	tmp := t.TempDir()
	bare := filepath.Join(tmp, "bare")
	work := filepath.Join(tmp, "work")
	clone := filepath.Join(tmp, "clone")

	gitRun(t, tmp, false, "init", "-q", "--bare", "-b", "main", bare)
	gitRun(t, tmp, false, "init", "-q", "-b", "main", work)
	gitRun(t, work, false, "config", "user.name", "Test")
	gitRun(t, work, false, "config", "user.email", "test@example.com")
	writeFile(t, filepath.Join(work, "a.txt"), "a\n")
	gitRun(t, work, false, "add", ".")
	gitRun(t, work, false, "commit", "-m", "a")
	gitRun(t, work, false, "remote", "add", "origin", bare)
	gitRun(t, work, false, "push", "-q", "-u", "origin", "main")

	gitRun(t, tmp, false, "clone", "-q", bare, clone)
	gitRun(t, clone, false, "config", "user.name", "Clone")
	gitRun(t, clone, false, "config", "user.email", "clone@example.com")
	writeFile(t, filepath.Join(clone, "b.txt"), "b\n")
	gitRun(t, clone, false, "add", ".")
	gitRun(t, clone, false, "commit", "-m", "b")
	gitRun(t, clone, false, "push", "-q", "origin", "main")

	// Diverge the local branch, then hide every git config so pull.rebase is
	// unset and git refuses to guess a reconciliation strategy.
	writeFile(t, filepath.Join(work, "c.txt"), "c\n")
	gitRun(t, work, false, "add", ".")
	gitRun(t, work, false, "commit", "-m", "c")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(tmp, "no-such-gitconfig"))

	out, err := Pull(work, "origin")
	if err != nil {
		t.Fatalf("pull with --no-rebase retry: %v (%s)", err, out)
	}
	if !strings.Contains(out, "Merge") {
		t.Fatalf("pull output lacks merge summary: %q", out)
	}
	log := gitRun(t, work, false, "log", "--oneline", "-3")
	if !strings.Contains(log, "Merge") {
		t.Fatalf("divergent pull did not create a merge commit: %s", log)
	}
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		if _, err := os.Stat(filepath.Join(work, name)); err != nil {
			t.Fatalf("merged file %s missing: %v", name, err)
		}
	}
}

func TestIsNonFastForwardError(t *testing.T) {
	cases := []struct {
		msg  string
		want bool
	}{
		{"! [rejected]        main -> main (non-fast-forward)", true},
		{"! [rejected]        main -> main (fetch first)", true},
		{"error: failed to push some refs to 'origin'\nhint: Updates were rejected because the remote contains work that you do not have locally.", false},
		{"Everything up-to-date", false},
		{"Updates were rejected because the tip of your current branch is behind", false},
	}
	for _, c := range cases {
		if got := IsNonFastForwardError(errString(c.msg)); got != c.want {
			t.Errorf("IsNonFastForwardError(%q) = %v, want %v", c.msg, got, c.want)
		}
	}
	if IsNonFastForwardError(nil) {
		t.Error("nil error must not classify as non-fast-forward")
	}
}
