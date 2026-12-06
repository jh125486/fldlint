// Package releasecheck holds the release-pipeline guards: the shape of the
// Release Please config, the release-npm.yml structure, and the Release Please
// version pins that must agree across the action, config, docs and Taskfile. `task workflows:test` runs them.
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

// Verify runs the file-based guards against the repository at root and returns
// every failure.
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
	taskfile := read("Taskfile.yml")
	add("release-npm.yml structure", CheckNPMWorkflow(workflow, read(".github/workflows/ci.yml")))
	add("npm release Task verifier", CheckNPMTaskVerifier(read(".github/actions/verify-task/action.yml"), read(".github/workflows/dependabot-auto-merge.yml"), workflow))
	add("npm release tasks", CheckNPMTasks(taskfile))
	add("release-please config", CheckConfig([]byte(read("release-please-config.json")), []byte(read(".release-please-manifest.json"))))
	add("release-please versions", CheckVersions(Versions{
		ReleasePleaseWorkflow: read(".github/workflows/release-please.yml"),
		Config:                read("release-please-config.json"),
		Docs:                  read("docs/releasing.md"),
		Taskfile:              taskfile,
	}, ActionVersion, ReleasePleaseVersion))
	return errs
}
