package git

import (
	"errors"
	"strings"
)

// Remote is a configured remote and the URL it fetches from.
type Remote struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// GetRemotes returns the configured remotes with their fetch URLs.
func GetRemotes(repoPath string) ([]Remote, error) {
	list := []Remote{}
	dir, err := repoDir(repoPath)
	if err != nil {
		return list, err
	}
	out, err := runGitRaw(dir, "remote", "-v")
	if err != nil {
		return list, repoErr(dir, err)
	}
	for _, line := range strings.Split(out, "\n") {
		// "origin\thttps://... (fetch)"
		name, rest, ok := strings.Cut(line, "\t")
		if !ok || !strings.HasSuffix(rest, " (fetch)") {
			continue
		}
		list = append(list, Remote{Name: name, URL: strings.TrimSuffix(rest, " (fetch)")})
	}
	return list, nil
}

// AddRemote adds a remote and fetches it, so its branches show up at once.
// If the fetch fails (wrong URL, no access) the remote is kept and the
// error says why; it can be fixed and fetched again.
func AddRemote(repoPath, name, url string) error {
	name, url = strings.TrimSpace(name), strings.TrimSpace(url)
	if name == "" || url == "" {
		return errors.New("remote name and URL are required")
	}
	if err := checkRev(name); err != nil {
		return err
	}
	if strings.HasPrefix(url, "-") {
		return errors.New("invalid remote URL")
	}
	dir, err := repoDir(repoPath)
	if err != nil {
		return err
	}
	if _, err := runGit(dir, "remote", "add", "--", name, url); err != nil {
		return repoErr(dir, err)
	}
	_, err = runGit(dir, "fetch", "--prune", "--", name)
	return repoErr(dir, err)
}

// RemoveRemote deletes a remote and its remote-tracking branches. Local
// branches are kept.
func RemoveRemote(repoPath, name string) error {
	dir, err := repoDir(repoPath)
	if err != nil {
		return err
	}
	if err := checkRev(name); err != nil {
		return err
	}
	_, err = runGit(dir, "remote", "remove", name)
	return repoErr(dir, err)
}

// FetchRemote fetches a remote and drops remote-tracking branches that were
// deleted there.
func FetchRemote(repoPath, name string) (string, error) {
	dir, err := repoDir(repoPath)
	if err != nil {
		return "", err
	}
	if err := checkRev(name); err != nil {
		return "", err
	}
	out, err := runGit(dir, "fetch", "--prune", "--", name)
	return out, repoErr(dir, err)
}

// DeleteBranch deletes a local branch. Without force git refuses when the
// branch has commits not merged anywhere else; the error says so.
func DeleteBranch(repoPath, name string, force bool) error {
	dir, err := repoDir(repoPath)
	if err != nil {
		return err
	}
	if err := checkRev(name); err != nil {
		return err
	}
	flag := "-d"
	if force {
		flag = "-D"
	}
	_, err = runGit(dir, "branch", flag, "--", name)
	return repoErr(dir, err)
}

// CreateTag tags target ("" for HEAD). With a message the tag is annotated
// (it records who tagged and when); without one it is a lightweight tag.
func CreateTag(repoPath, name, target, message string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("tag name is required")
	}
	if err := checkRev(name); err != nil {
		return err
	}
	if target == "" {
		target = "HEAD"
	} else if err := checkRev(target); err != nil {
		return err
	}
	dir, err := repoDir(repoPath)
	if err != nil {
		return err
	}
	args := []string{"tag", name, target}
	if m := strings.TrimSpace(message); m != "" {
		args = []string{"tag", "-a", "-m", m, name, target}
	}
	_, err = runGit(dir, args...)
	return repoErr(dir, err)
}

// DeleteTag deletes a local tag. A tag already pushed stays on the remote.
func DeleteTag(repoPath, name string) error {
	dir, err := repoDir(repoPath)
	if err != nil {
		return err
	}
	if err := checkRev(name); err != nil {
		return err
	}
	_, err = runGit(dir, "tag", "-d", name)
	return repoErr(dir, err)
}
