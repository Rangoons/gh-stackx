package stackx

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

var (
	reURLScheme = regexp.MustCompile(`^[a-z+]+://[^/]+/`)
	reSCPHost   = regexp.MustCompile(`^[^@/]+@[^:]+:`)
	reDotGit    = regexp.MustCompile(`\.git$`)
)

// repoFromURL turns a remote URL into owner and repo.
func repoFromURL(url string) (owner, repo string) {
	nwo := reURLScheme.ReplaceAllString(url, "")
	nwo = reSCPHost.ReplaceAllString(nwo, "")
	nwo = reDotGit.ReplaceAllString(nwo, "")
	owner, repo, _ = strings.Cut(nwo, "/")
	return owner, repo
}

type prInfo struct {
	Additions    int    `json:"additions"`
	Deletions    int    `json:"deletions"`
	ChangedFiles int    `json:"changedFiles"`
	BaseRefName  string `json:"baseRefName"`
	Author       *struct {
		Login string `json:"login"`
	} `json:"author"`
}

// loadPRs reads each PR's diff size, base and author in one GraphQL query.
// Failure is a warning: the guards that need sizes then skip them.
func (a *App) loadPRs() {
	if os.Getenv("STACKX_NO_GH") == "1" {
		return
	}
	var q strings.Builder
	for _, l := range a.layers {
		if l.PRNum != "" {
			fmt.Fprintf(&q, " p%s: pullRequest(number: %s) { additions deletions changedFiles baseRefName author { login } }", l.PRNum, l.PRNum)
		}
	}
	if q.Len() == 0 {
		return
	}
	url, _ := a.Git.Run("remote", "get-url", a.remote)
	owner, repo := repoFromURL(url)
	cmd := exec.Command("gh", "api", "graphql",
		"-f", "query=query($o: String!, $n: String!) { repository(owner: $o, name: $n) {"+q.String()+" } }",
		"-f", "o="+owner, "-f", "n="+repo)
	cmd.Dir = a.Git.Dir
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		first, _, _ := strings.Cut(errb.String(), "\n")
		a.warn("could not read PR sizes from GitHub: %s", first)
		return
	}
	var resp struct {
		Data struct {
			Repository map[string]*prInfo `json:"repository"`
		} `json:"data"`
	}
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
		a.warn("could not read PR sizes from GitHub: %v", err)
		return
	}
	for _, l := range a.layers {
		if l.PRNum == "" {
			continue
		}
		p := resp.Data.Repository["p"+l.PRNum]
		if p == nil {
			continue
		}
		l.PR = Stat{Files: p.ChangedFiles, Add: p.Additions, Del: p.Deletions, Known: true}
		l.PRBase = p.BaseRefName
		l.PRAuth = "?"
		if p.Author != nil && p.Author.Login != "" {
			l.PRAuth = p.Author.Login
		}
	}
}
