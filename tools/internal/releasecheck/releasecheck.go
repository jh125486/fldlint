// Package releasecheck holds the release-pipeline guards: the shape of the
// Release Please config, the release-npm.yml publish invariants and inline
// heredocs, and the Release Please version pins that must agree across the
// action, config, docs and Taskfile. `task workflows:test` runs them.
package releasecheck

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// Release Please CLI version bundled in the pinned action (see the
// release-please.yml action SHA). Bump all of these together.
const (
	ActionVersion        = "v5.0.0"
	ReleasePleaseVersion = "17.6.0"
)

const (
	heredocOpener = "node --input-type=module <<'NODE'"
	terminator    = "NODE"
)

// HeredocBlocks returns the dedented bodies of the `node --input-type=module
// <<'NODE'` heredocs in a workflow, in order.
func HeredocBlocks(workflow string) []string {
	lines := strings.Split(workflow, "\n")
	var blocks []string
	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimLeft(lines[i], " ")
		if trimmed != heredocOpener {
			continue
		}
		indent := lines[i][:len(lines[i])-len(trimmed)]
		// The body sits between the opener and a line that is exactly indent+NODE;
		// the terminator may not directly follow the opener (as in the original regex).
		for j := i + 2; j < len(lines); j++ {
			if lines[j] != indent+terminator {
				continue
			}
			body := make([]string, 0, j-i-1)
			for _, line := range lines[i+1 : j] {
				body = append(body, strings.TrimPrefix(line, indent))
			}
			blocks = append(blocks, strings.Join(body, "\n"))
			i = j
			break
		}
	}
	return blocks
}

var openerRe = regexp.MustCompile(`<<-?\s*["'\\]?\w+`)

// CheckHeredocs checks that every heredoc opener in the workflow is one of the
// extracted blocks, so the syntax and lint checks cannot miss one.
func CheckHeredocs(workflow string) error {
	openers := len(openerRe.FindAllString(workflow, -1))
	inline := strings.Count(workflow, "--input-type")
	blocks := len(HeredocBlocks(workflow))
	if blocks < 4 {
		return fmt.Errorf("expected at least 4 heredocs, found %d", blocks)
	}
	if openers != blocks {
		return errors.New("a heredoc opener variant is not matched by the extractor")
	}
	if inline != blocks {
		return errors.New("an --input-type invocation is not matched by the extractor")
	}
	return nil
}

var (
	jobStartRe     = regexp.MustCompile(`^  [a-z][\w-]*:$`)
	environmentRe  = regexp.MustCompile(`(?m)^    environment: release$`)
	idTokenWriteRe = regexp.MustCompile(`(?m)^      id-token: write$`)
	anyIDTokenRe   = regexp.MustCompile(`id-token:\s*write`)
	secretsRe      = regexp.MustCompile(`secrets\.`)
	npmExecRe      = regexp.MustCompile(`execFileSync\("npm", \[[^\]]*\]`)
	publishWordRe  = regexp.MustCompile(`\bnpm publish\b|"publish"`)
	tokenRe        = regexp.MustCompile(`NODE_AUTH_TOKEN|NPM_TOKEN`)
)

// splitJobs splits the text after `jobs:` at each two-space-indented key.
func splitJobs(text string) map[string]string {
	lines := strings.SplitAfter(text, "\n")
	var parts []string
	var cur strings.Builder
	for _, line := range lines {
		if jobStartRe.MatchString(strings.TrimSuffix(line, "\n")) && strings.HasSuffix(line, "\n") {
			parts = append(parts, cur.String())
			cur.Reset()
			line = line[2:]
		}
		cur.WriteString(line)
	}
	parts = append(parts, cur.String())
	jobs := map[string]string{}
	for _, part := range parts {
		if part == "" {
			continue
		}
		name, _, _ := strings.Cut(part, ":")
		jobs[name] = part
	}
	return jobs
}

// CheckPublishInvariants checks the trusted-publishing invariants of
// release-npm.yml: the publish job alone holds id-token and the release
// environment, no registry-url or secrets, and every publish has provenance.
func CheckPublishInvariants(workflow string) error {
	jobsAt := strings.Index(workflow, "\njobs:\n")
	start := min(max(jobsAt+7, 0), len(workflow))
	jobs := splitJobs(workflow[start:])
	names := make([]string, 0, len(jobs))
	for name := range jobs {
		names = append(names, name)
	}
	sort.Strings(names)
	if !slices.Equal(names, []string{"build", "publish"}) {
		return fmt.Errorf("jobs are %q, want [build publish]", names)
	}
	head := workflow
	if jobsAt >= 0 {
		head = workflow[:jobsAt]
	} else if len(head) > 0 {
		head = head[:len(head)-1] // slice(0, -1)
	}
	switch {
	case !environmentRe.MatchString(jobs["publish"]):
		return errors.New("the publish job must use environment: release")
	case !idTokenWriteRe.MatchString(jobs["publish"]):
		return errors.New("the publish job must have id-token: write")
	case anyIDTokenRe.MatchString(jobs["build"]):
		return errors.New("the build job must not have id-token: write")
	case anyIDTokenRe.MatchString(head):
		return errors.New("the workflow level must not have id-token: write")
	case strings.Contains(workflow, "registry-url"):
		return errors.New("registry-url must not be set")
	case secretsRe.MatchString(jobs["publish"]):
		return errors.New("the publish job must not reference secrets")
	}
	var publishes []string
	for _, text := range npmExecRe.FindAllString(workflow, -1) {
		if strings.Contains(text, `"publish"`) {
			publishes = append(publishes, text)
		}
	}
	if len(publishes) < 1 {
		return errors.New("expected at least one npm publish invocation")
	}
	if len(publishWordRe.FindAllString(workflow, -1)) != len(publishes) {
		return errors.New("an npm publish invocation is not recognised")
	}
	for _, text := range publishes {
		if !strings.Contains(text, `"--provenance"`) {
			return fmt.Errorf("npm publish without --provenance: %s", text)
		}
	}
	return nil
}

// CheckNoTokens checks that the workflow references no npm token secrets.
func CheckNoTokens(workflow string) error {
	if m := tokenRe.FindString(workflow); m != "" {
		return fmt.Errorf("release-npm.yml references %s", m)
	}
	return nil
}

var schemaRe = regexp.MustCompile(`^https://raw\.githubusercontent\.com/googleapis/release-please/v\d+\.\d+\.\d+/schemas/config\.json$`)

func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case string:
		return x != ""
	case bool:
		return x
	case float64:
		return x != 0
	default:
		return true
	}
}

// optionalArray returns v as an array; absent (null) is empty, any other type is an error.
func optionalArray(v any, what string) ([]any, error) {
	if v == nil {
		return nil, nil
	}
	a, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("%s must be an array", what)
	}
	return a, nil
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

// CheckConfig checks the structure of release-please-config.json against the
// manifest: schema URL, per-package release type and component, extra-files,
// unique components, linked-versions components and manifest paths.
func CheckConfig(configJSON, manifestJSON []byte) error {
	var config map[string]any
	if err := json.Unmarshal(configJSON, &config); err != nil {
		return err
	}
	var manifest map[string]any
	if err := json.Unmarshal(manifestJSON, &manifest); err != nil {
		return err
	}
	if config == nil || manifest == nil {
		return errors.New("config and manifest must be JSON objects")
	}
	if !schemaRe.MatchString(str(config["$schema"])) {
		return fmt.Errorf("$schema %v does not match the release-please schema URL", config["$schema"])
	}
	packages, ok := config["packages"].(map[string]any)
	if !ok {
		return errors.New("packages must be an object")
	}
	paths := make([]string, 0, len(packages))
	for path := range packages {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	var components []string
	for _, path := range paths {
		pkg, _ := packages[path].(map[string]any)
		if !truthy(pkg["release-type"]) {
			return fmt.Errorf("%s needs a release-type", path)
		}
		if !truthy(pkg["component"]) {
			return fmt.Errorf("%s needs a component", path)
		}
		component, _ := json.Marshal(pkg["component"])
		components = append(components, string(component))
		extras, err := optionalArray(pkg["extra-files"], path+" extra-files")
		if err != nil {
			return err
		}
		for _, e := range extras {
			extra, _ := e.(map[string]any)
			if !truthy(extra["type"]) || !truthy(extra["path"]) {
				return fmt.Errorf("%s extra-file needs type and path", path)
			}
			if slices.Contains([]string{"json", "yaml", "toml"}, str(extra["type"])) && !strings.HasPrefix(str(extra["jsonpath"]), "$.") {
				return fmt.Errorf("%s %v: jsonpath must start with a dollar and dot", path, extra["path"])
			}
		}
	}
	unique := slices.Clone(components)
	slices.Sort(unique)
	if len(slices.Compact(unique)) != len(components) {
		return errors.New("components must be unique")
	}
	plugins, err := optionalArray(config["plugins"], "plugins")
	if err != nil {
		return err
	}
	for _, p := range plugins {
		plugin, _ := p.(map[string]any)
		if plugin["type"] != "linked-versions" {
			continue
		}
		linked, ok := plugin["components"].([]any)
		if !ok {
			return errors.New("linked-versions plugin needs a components array")
		}
		for _, c := range linked {
			encoded, _ := json.Marshal(c)
			if !slices.Contains(components, string(encoded)) {
				return fmt.Errorf("linked component %v is not configured", c)
			}
		}
	}
	for path := range manifest {
		if _, ok := packages[path]; !ok {
			return fmt.Errorf("%s in manifest but not in config", path)
		}
	}
	return nil
}

// Versions holds the files that pin the Release Please version.
type Versions struct {
	ReleasePleaseWorkflow string
	Config                string
	Docs                  string
	Taskfile              string
}

var docPinRe = regexp.MustCompile(`release-please@([0-9.]+)`)

// CheckVersions checks that the action pin comment, the config schema URL, the
// docs and the Taskfile pin all agree on actionVersion and cliVersion.
func CheckVersions(in Versions, actionVersion, cliVersion string) error {
	action := regexp.MustCompile(`googleapis/release-please-action@[0-9a-f]{40} # ` + regexp.QuoteMeta(actionVersion) + `\b`)
	if !action.MatchString(in.ReleasePleaseWorkflow) {
		return fmt.Errorf("release-please.yml does not pin the action at %s", actionVersion)
	}
	if !strings.Contains(in.Config, "/release-please/v"+cliVersion+"/schemas/config.json") {
		return fmt.Errorf("release-please-config.json schema URL is not v%s", cliVersion)
	}
	pins := docPinRe.FindAllStringSubmatch(in.Docs, -1)
	if len(pins) < 1 {
		return errors.New("docs/releasing.md should pin release-please")
	}
	for _, pin := range pins {
		if pin[1] != cliVersion {
			return fmt.Errorf("docs/releasing.md pins release-please@%s, want %s", pin[1], cliVersion)
		}
	}
	task := regexp.MustCompile(`RELEASE_PLEASE: release-please@` + regexp.QuoteMeta(cliVersion) + `\s`)
	if !task.MatchString(in.Taskfile) {
		return fmt.Errorf("the Taskfile RELEASE_PLEASE is not release-please@%s", cliVersion)
	}
	return nil
}

// Verify runs the file-based guards (everything except the node-backed heredoc
// checks) against the repository at root and returns every failure.
func Verify(root string) []error {
	var errs []error
	read := func(rel string) string {
		b, err := os.ReadFile(filepath.Join(root, rel)) //nolint:gosec // G304: fixed repository-relative paths
		if err != nil {
			errs = append(errs, err)
			return ""
		}
		return string(b)
	}
	add := func(name string, err error) {
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
		}
	}
	workflow := read(".github/workflows/release-npm.yml")
	add("release-npm.yml heredocs", CheckHeredocs(workflow))
	add("release-npm.yml publish invariants", CheckPublishInvariants(workflow))
	add("release-npm.yml tokens", CheckNoTokens(workflow))
	add("release-please config", CheckConfig([]byte(read("release-please-config.json")), []byte(read(".release-please-manifest.json"))))
	add("release-please versions", CheckVersions(Versions{
		ReleasePleaseWorkflow: read(".github/workflows/release-please.yml"),
		Config:                read("release-please-config.json"),
		Docs:                  read("docs/releasing.md"),
		Taskfile:              read("Taskfile.yml"),
	}, ActionVersion, ReleasePleaseVersion))
	return errs
}
