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

// ghSkipped reports whether a remote call is off: STACKX_NO_GH=1 and no hook
// file named by the env var hook.
func ghSkipped(hook string) bool {
	return os.Getenv(hook) == "" && os.Getenv("STACKX_NO_GH") == "1"
}

// ghAPI reads a JSON response into v: from the file the env var hook names
// when set (tests), otherwise from `gh api <args(owner, repo)>` for the
// remote's repository. A failure (missing file, gh error, bad JSON) warns
// "<what>: <reason>" with gh's first stderr line and returns false.
func (a *App) ghAPI(hook, what string, args func(owner, repo string) []string, v any) bool {
	var out []byte
	if p := os.Getenv(hook); p != "" {
		b, err := os.ReadFile(p)
		if err != nil {
			a.warn("%s: %v", what, err)
			return false
		}
		out = b
	} else {
		url, _ := a.Git.Run("remote", "get-url", a.remote)
		cmd := exec.Command("gh", append([]string{"api"}, args(repoFromURL(url))...)...)
		cmd.Dir = a.Git.Dir
		var outb, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &outb, &errb
		if err := cmd.Run(); err != nil {
			first, _, _ := strings.Cut(errb.String(), "\n")
			a.warn("%s: %s", what, first)
			return false
		}
		out = outb.Bytes()
	}
	if err := json.Unmarshal(out, v); err != nil {
		a.warn("%s: %v", what, err)
		return false
	}
	return true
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

// loadPRs reads each PR's diff size, base and author, and the signed-in
// login, in one GraphQL query. Failure is a warning: the guards that need
// sizes then skip them, and push reports owners as unknown.
func (a *App) loadPRs() {
	hook := "STACKX_PR_JSON"
	if ghSkipped(hook) {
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
	var resp struct {
		Data struct {
			Viewer *struct {
				Login string `json:"login"`
			} `json:"viewer"`
			Repository map[string]*prInfo `json:"repository"`
		} `json:"data"`
	}
	if !a.ghAPI(hook, "could not read PR sizes from the remote", func(owner, repo string) []string {
		return []string{"graphql",
			"-f", "query=query($o: String!, $n: String!) { viewer { login } repository(owner: $o, name: $n) {" + q.String() + " } }",
			"-f", "o=" + owner, "-f", "n=" + repo}
	}, &resp) {
		a.prsFailed = true
		return
	}
	a.prsLoaded = true
	if resp.Data.Viewer != nil {
		a.viewer = resp.Data.Viewer.Login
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
