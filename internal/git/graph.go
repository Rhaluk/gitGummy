package git

import (
	"strconv"
	"strings"
)

// GetCommitLog returns commits of all branches, tags and HEAD, newest first in
// date order (children always before their parents), as packed text: one line
// per commit with tab-separated fields
//
//	hash \t parent hashes (space-separated) \t author unix time \t author name \t author email \t subject
//
// The subject is last, so it may itself contain tabs. Packed text instead of
// a struct per commit keeps large histories cheap to produce, send to the
// frontend and parse there (about 140 bytes per commit).
//
// skip and limit page through the same ordering; limit <= 0 means no limit.
// It uses the git CLI, not go-git, which cannot read packs that git names
// "loose-*" (e.g. after `git maintenance`).
func GetCommitLog(repoPath string, skip, limit int) (string, error) {
	dir, err := repoDir(repoPath)
	if err != nil {
		return "", err
	}
	args := []string{
		"-c", "log.showSignature=false",
		"log", "--all", "--date-order", "--no-color",
		"--format=%H%x09%P%x09%at%x09%an%x09%ae%x09%s",
	}
	if skip > 0 {
		args = append(args, "--skip="+strconv.Itoa(skip))
	}
	if limit > 0 {
		args = append(args, "-n", strconv.Itoa(limit))
	}
	// A fresh `git init` has no refs: git prints nothing and succeeds.
	out, err := runGitRaw(dir, args...)
	return out, repoErr(dir, err)
}

// Ref is a branch, remote-tracking branch or tag pointing at a commit.
type Ref struct {
	Name string `json:"name"`
	// Kind is "branch", "remote" or "tag".
	Kind string `json:"kind"`
	// Hash is the commit the ref points at (annotated tags are peeled).
	Hash string `json:"hash"`
}

// RefsInfo describes HEAD and every ref of a repository.
type RefsInfo struct {
	// Head is the commit HEAD points at, or "" in a repository without commits.
	Head string `json:"head"`
	// Branch is the checked-out branch, or "" when HEAD is detached.
	Branch string `json:"branch"`
	// Stash is the latest stash commit, or "" when there are no stashes.
	Stash string `json:"stash"`
	Refs  []Ref  `json:"refs"`
}

// GetRefs lists HEAD, local and remote branches and tags. It normally costs
// a single git process: %(HEAD) marks the checked-out branch, so HEAD only
// needs its own lookup when it is detached.
func GetRefs(repoPath string) (RefsInfo, error) {
	info := RefsInfo{Refs: []Ref{}}
	dir, err := repoDir(repoPath)
	if err != nil {
		return info, err
	}

	out, err := runGitRaw(dir, "for-each-ref",
		"--format=%(HEAD)%09%(objectname)%09%(*objectname)%09%(refname)",
		"refs/heads", "refs/remotes", "refs/tags", "refs/stash")
	if err != nil {
		return info, repoErr(dir, err)
	}
	for _, line := range strings.Split(out, "\n") {
		f := strings.SplitN(line, "\t", 4)
		if len(f) != 4 {
			continue
		}
		hash := f[1]
		if f[2] != "" {
			hash = f[2] // peeled annotated tag
		}
		name := f[3]
		var ref Ref
		switch {
		case strings.HasPrefix(name, "refs/heads/"):
			ref = Ref{Name: strings.TrimPrefix(name, "refs/heads/"), Kind: "branch"}
			if f[0] == "*" {
				info.Branch = ref.Name
				info.Head = hash
			}
		case strings.HasPrefix(name, "refs/remotes/"):
			if strings.HasSuffix(name, "/HEAD") {
				continue // origin/HEAD only repeats the default branch
			}
			ref = Ref{Name: strings.TrimPrefix(name, "refs/remotes/"), Kind: "remote"}
		case name == "refs/stash":
			info.Stash = hash
			continue
		case strings.HasPrefix(name, "refs/tags/"):
			ref = Ref{Name: strings.TrimPrefix(name, "refs/tags/"), Kind: "tag"}
		default:
			continue
		}
		ref.Hash = hash
		info.Refs = append(info.Refs, ref)
	}

	if info.Branch == "" {
		// Detached HEAD, or no commits yet.
		if head, err := runGit(dir, "rev-parse", "-q", "--verify", "HEAD"); err == nil {
			info.Head = head
		}
	}
	return info, nil
}

// GetCommitMessage returns the full message of commit hash.
func GetCommitMessage(repoPath, hash string) (string, error) {
	dir, err := repoDir(repoPath)
	if err != nil {
		return "", err
	}
	if err := checkRev(hash); err != nil {
		return "", err
	}
	out, err := runGitRaw(dir, "show", "-s", "--format=%B", hash)
	if err != nil {
		return "", repoErr(dir, err)
	}
	return strings.TrimSpace(out), nil
}

// GetCommitBodyPreviews returns the first non-empty body line (excluding
// common Git trailers, truncated to 140 runes) for each requested commit hash.
// Kept separate from GetCommitLog so 100k-commit histories remain compact while
// visible rows in the viewport can show inline commit descriptions.
func GetCommitBodyPreviews(repoPath string, hashes []string) (map[string]string, error) {
	res := make(map[string]string, len(hashes))
	if len(hashes) == 0 {
		return res, nil
	}
	dir, err := repoDir(repoPath)
	if err != nil {
		return nil, err
	}
	args := make([]string, 0, 5+len(hashes))
	args = append(args, "-c", "log.showSignature=false", "log", "--no-walk", "--no-color", "--format=%H%x09%b%x00")
	for _, h := range hashes {
		if len(h) >= 7 && len(h) <= 64 && checkRev(h) == nil {
			args = append(args, h)
		}
	}
	if len(args) == 5 {
		return res, nil
	}
	out, err := runGitRaw(dir, args...)
	if err != nil {
		return nil, repoErr(dir, err)
	}
	for _, rec := range strings.Split(out, "\x00") {
		rec = strings.TrimLeft(rec, "\r\n")
		if rec == "" {
			continue
		}
		tab := strings.IndexByte(rec, '\t')
		if tab <= 0 {
			continue
		}
		hash := rec[:tab]
		body := rec[tab+1:]
		res[hash] = firstBodyPreviewLine(body)
	}
	return res, nil
}

func firstBodyPreviewLine(body string) string {
	for _, raw := range strings.Split(body, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "signed-off-by:") ||
			strings.HasPrefix(lower, "co-authored-by:") ||
			strings.HasPrefix(lower, "reviewed-by:") ||
			strings.HasPrefix(lower, "tested-by:") ||
			strings.HasPrefix(lower, "acked-by:") {
			continue
		}
		runes := []rune(line)
		if len(runes) > 140 {
			return string(runes[:140]) + "…"
		}
		return line
	}
	return ""
}
