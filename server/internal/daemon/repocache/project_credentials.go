package repocache

import (
	"context"
	"fmt"
	"net/url"
	"path"
	"strconv"
	"strings"
)

type projectSetting struct {
	section, repoURL, key, value string
}

func (s projectSetting) configKey() string {
	return s.section + "." + s.repoURL + "." + s.key
}

// WithProjectCredentials scopes daemon Git commands to a task's dynamic
// credential helper, including lazy fetches during checkout.
func WithProjectCredentials(ctx context.Context, repoURL, helperURL, taskToken string) context.Context {
	auth := remoteAuthEnv{taskToken: taskToken, secrets: []string{taskToken}}
	for _, setting := range projectCredentialSettings(repoURL, helperURL) {
		auth.config = append(auth.config, [2]string{setting.configKey(), setting.value})
	}
	return context.WithValue(ctx, remoteAuthEnvKey{}, auth)
}

// ProjectCredentialEnv appends settings after existing Git config entries.
// The caller supplies MULTICA_TOKEN separately.
func ProjectCredentialEnv(repoURLs []string, helperURL string, offset int) map[string]string {
	env := make(map[string]string)
	n := offset
	for _, repoURL := range repoURLs {
		for _, setting := range projectCredentialSettings(repoURL, helperURL) {
			idx := strconv.Itoa(n)
			env["GIT_CONFIG_KEY_"+idx] = setting.configKey()
			env["GIT_CONFIG_VALUE_"+idx] = setting.value
			n++
		}
	}
	if n > offset {
		env["GIT_CONFIG_COUNT"] = strconv.Itoa(n)
	}
	return env
}

func projectCredentialSettings(repoURL, helperURL string) []projectSetting {
	u, err := url.Parse(repoURL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.ContainsAny(repoURL, "?#*\r\n") || strings.ContainsAny(u.Path, "\x00\r\n") {
		return nil
	}
	repoPath := strings.TrimSuffix(u.Path, "/")
	if repoPath == "" || path.Clean(repoPath) != repoPath {
		return nil
	}
	endpoint, err := url.Parse(helperURL)
	if err != nil || endpoint.Scheme != "http" || endpoint.User != nil || strings.ContainsAny(helperURL, "?#\r\n") {
		return nil
	}
	switch endpoint.Hostname() {
	case "127.0.0.1", "localhost", "::1":
	default:
		return nil
	}
	// Git URL scopes also match descendants. Check the exact credential
	// tuple before contacting the daemon. Send only that tuple, never Git's
	// store/erase payload; curl reads task auth from a pipe, not argv.
	body := "protocol=https\nhost=" + u.Host + "\npath=" + repoPath[1:] + "\n\n"
	helper := fmt.Sprintf(`!f() {
  [ "$1" = get ] || return 0
  protocol= host= path=
  while IFS= read -r line && [ -n "$line" ]; do
    case "$line" in
      protocol=*) protocol=${line#*=} ;;
      host=*) host=${line#*=} ;;
      path=*) path=${line#*=} ;;
    esac
  done
  `+loadGitTaskToken+`
  if [ "$protocol" = https ] && [ "$host" = %s ] && [ "$path" = %s ] && [ -n "$MULTICA_TOKEN" ]; then
    printf 'Authorization: Bearer %%s\n' "$MULTICA_TOKEN" | curl -q -fsS --noproxy '*' --max-time 10 -H @- -H 'Content-Type: text/plain' --data-binary %s %s || echo quit=true
  else
    echo quit=true
  fi
}; f`, shellSingleQuoted(u.Host), shellSingleQuoted(repoPath[1:]), shellSingleQuoted(body), shellSingleQuoted(helperURL))
	return []projectSetting{
		{"credential", repoURL, "useHttpPath", "true"},
		{"credential", repoURL, "helper", ""}, // Reset inherited helpers.
		{"credential", repoURL, "helper", helper},
		{"http", repoURL, "followRedirects", "false"},
	}
}
