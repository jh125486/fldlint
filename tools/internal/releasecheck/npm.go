package releasecheck

import (
	_ "embed"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/jh125486/fldlint/tools/internal/automerge"
)

// npmWorkflow is the reviewable allowlist for the complete workflow. Keep it
// in sync with release-npm.yml when intentionally changing the release jobs.
//
//go:embed testdata/release-npm.yml
var npmWorkflow string

const (
	taskSetupAction  = "arduino/setup-task"
	taskVerifyAction = "./.github/actions/verify-task"
)

var (
	releaseTask   = regexp.MustCompile(`^task release:npm:[a-z-]+$`)
	actionPin     = regexp.MustCompile(`^([A-Za-z0-9._-]+/[A-Za-z0-9._/-]+)@([0-9a-f]{40})$`)
	actionVersion = regexp.MustCompile(`^v[0-9]+(\.[0-9]+)*$`)
	taskVersion   = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
)

// CheckNPMWorkflow guards the entire workflow and its use of the action pins
// and Task version used by CI.
func CheckNPMWorkflow(workflow, ci string) error {
	lines, err := automerge.Read(workflow)
	if err != nil {
		return err
	}
	releaseVersions := setupTaskVersions(lines)
	ciLines := ciStepSettings(ci)
	ciPins := map[string][]automerge.Line{}
	for _, line := range ciLines {
		if line.Key == "uses" {
			action, _, _ := strings.Cut(line.Value, "@")
			action = strings.ToLower(action)
			ciPins[action] = append(ciPins[action], line)
		}
	}
	for i := range lines {
		line := &lines[i]
		switch {
		case line.Key == "run" && !releaseTask.MatchString(line.Value):
			return fmt.Errorf("line %d: run must be a single release:npm task call", line.Num)
		case line.Key == "uses" && line.Value != taskVerifyAction:
			pin := actionPin.FindStringSubmatch(line.Value)
			if pin == nil || !actionVersion.MatchString(line.Comment) {
				return fmt.Errorf("line %d: action must be pinned to a full SHA with a version comment", line.Num)
			}
			// CI need not use download-artifact. The Dependabot guard uses
			// release-npm.yml as the source for that pin.
			ciUses := ciPins[strings.ToLower(pin[1])]
			if len(ciUses) == 0 && pin[1] != "actions/download-artifact" {
				return fmt.Errorf("%s pin must match ci.yml", pin[1])
			}
			if slices.ContainsFunc(ciUses, func(ciUse automerge.Line) bool {
				return ciUse.Value != line.Value || ciUse.Comment != line.Comment
			}) {
				return fmt.Errorf("%s pin must match ci.yml", pin[1])
			}
			line.Value = pin[1] + "@<sha>"
		case line.Key == "version" && taskVersion.MatchString(line.Value):
			line.Value = "<task-version>"
		}
	}
	if automerge.Render(lines) != npmWorkflow {
		return fmt.Errorf("workflow differs from the expected release-npm.yml structure")
	}
	ciVersions := setupTaskVersions(ciLines)
	if len(releaseVersions) != 2 || len(ciVersions) == 0 {
		return fmt.Errorf("both Task versions must match ci.yml")
	}
	for _, version := range ciVersions {
		if !taskVersion.MatchString(version) || releaseVersions[0] != version || releaseVersions[1] != version {
			return fmt.Errorf("both Task versions must match ci.yml")
		}
	}
	return nil
}

// ciStepSettings projects only the action pin and input settings from CI's
// block-style job steps. Its shell and string values can use YAML forms the
// stricter release-workflow reader does not accept.
func ciStepSettings(ci string) []automerge.Line {
	var result []automerge.Line
	inJobs, inSteps := false, false
	for _, raw := range strings.Split(ci, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line, comment, _ := strings.Cut(line, " #")
		line, comment = strings.TrimSpace(line), strings.TrimSpace(comment)
		indent := len(raw) - len(strings.TrimLeft(raw, " "))
		if indent == 0 {
			inJobs = line == "jobs:"
		}
		if indent < 6 {
			inSteps = inJobs && indent == 4 && line == "steps:"
		}
		if !inSteps {
			continue
		}
		if indent == 6 && strings.HasPrefix(line, "- ") {
			result = append(result, automerge.Line{Indent: 6, Dash: true})
			line = strings.TrimPrefix(line, "- ")
			indent = 8
		}
		// A step's first key is handled like any other, so "- with:" counts.
		if line == "with:" && indent == 8 {
			result = append(result, automerge.Line{Indent: 8, Key: "with"})
			continue
		}
		key, value, _ := strings.Cut(line, ":")
		switch {
		case indent == 8 && key == "uses", indent == 10 && key == "version":
			value = strings.TrimSpace(value)
			if len(value) >= 2 && (value[0] == '\'' || value[0] == '"') && value[len(value)-1] == value[0] {
				value = value[1 : len(value)-1]
			}
			result = append(result, automerge.Line{Indent: indent, Key: key, Value: value, Comment: comment})
		case indent == 8:
			result = append(result, automerge.Line{Indent: 8})
		}
	}
	return result
}

// setupTaskVersions locates each setup-task step's own with.version.
func setupTaskVersions(lines []automerge.Line) []string {
	var versions []string
	var action, version string
	var with bool
	save := func() {
		if strings.HasPrefix(action, taskSetupAction+"@") {
			versions = append(versions, version)
		}
	}
	for _, line := range lines {
		switch {
		case line.Indent < 6 || line.Indent == 6 && line.Dash:
			save()
			action, version, with = "", "", false
			if line.Key == "uses" {
				action = line.Value
			}
		case line.Indent == 8:
			with = line.Key == "with" && line.Value == ""
			if line.Key == "uses" {
				action = line.Value
			}
		case line.Indent == 10 && with && line.Key == "version":
			version = line.Value
		}
	}
	save()
	return versions
}

//go:embed testdata/verify-task-action.yml
var taskVerifier string

// CheckNPMTaskVerifier guards the composite script and checks that it uses the
// hash already recorded by the Dependabot workflow for the installed version.
func CheckNPMTaskVerifier(action, dependabot, workflow string) error {
	canonical, facts, err := automerge.Canonical(action)
	if err != nil {
		return err
	}
	if canonical != taskVerifier {
		return fmt.Errorf("action differs from the expected Task verifier structure")
	}
	_, expected, err := automerge.Canonical(dependabot)
	if err != nil {
		return fmt.Errorf("read Dependabot Task checksum: %w", err)
	}
	if facts.TaskSHA256 != expected.TaskSHA256 || facts.TaskHashVersion != expected.TaskHashVersion {
		return fmt.Errorf("the Task verifier version and checksum must match the Dependabot workflow")
	}
	lines, err := automerge.Read(workflow)
	if err != nil {
		return err
	}
	versions := setupTaskVersions(lines)
	if len(versions) != 2 || versions[0] != facts.TaskHashVersion || versions[1] != facts.TaskHashVersion {
		return fmt.Errorf("the Task verifier version must match both npm release installs")
	}
	return nil
}

// npmTaskDefinitions contains the five production task bodies called by the
// workflow. Changes to their commands or execution settings must update it.
//
//go:embed testdata/npm-release-tasks.yml
var npmTaskDefinitions string

var (
	taskHeader      = regexp.MustCompile(`^  ([a-zA-Z0-9:_-]+):$`)
	literalTaskVar  = regexp.MustCompile(`^  (GEN_FILES|GOLANGCI_LINT|ACTIONLINT|ZIZMOR|RELEASE_PLEASE): [a-zA-Z0-9@_./ -]+$`)
	npmReleaseTasks = [...]string{
		"release:npm:verify-checkout",
		"release:npm:verify-manifests",
		"release:npm:digest",
		"release:npm:verify-tarballs",
		"release:npm:publish",
	}
)

// CheckNPMTasks guards the workflow's production task definitions and rejects
// unfamiliar global Taskfile settings that could affect how those tasks run.
func CheckNPMTasks(taskfile string) error {
	expected, err := readNPMTasks("tasks:\n" + npmTaskDefinitions)
	if err != nil {
		return fmt.Errorf("read expected definitions: %w", err)
	}
	actual, err := readNPMTasks(taskfile)
	if err != nil {
		return err
	}
	for _, name := range npmReleaseTasks {
		if expected[name] == "" || actual[name] != expected[name] {
			return fmt.Errorf("%s differs from the expected definition", name)
		}
	}
	return nil
}

func readNPMTasks(taskfile string) (map[string]string, error) {
	// This is a deliberately narrow reader for the repository's block-style
	// Taskfile. Keep settings under the task key in the comparison, so adding
	// deps, preconditions, environment, or other execution controls is caught.
	lines := strings.Split(strings.ReplaceAll(taskfile, "\r\n", "\n"), "\n")
	definitions := map[string]string{}
	sections := map[string]bool{}
	var section, name string
	var start, count int
	save := func(end int) {
		if name == "" {
			return
		}
		// Blank lines and comments at task-header indentation belong to
		// the gap between tasks. Keep deeper comments in the task body.
		for end > start {
			line := lines[end-1]
			trimmed := strings.TrimSpace(line)
			if trimmed != "" && (strings.HasPrefix(line, "   ") || !strings.HasPrefix(trimmed, "#")) {
				break
			}
			end--
		}
		definitions[name] = strings.Join(lines[start:end], "\n")
	}
	for i, line := range lines {
		if trimmed := strings.TrimSpace(line); trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if !strings.HasPrefix(line, " ") {
			save(i)
			name = ""
			switch line {
			case "version: '3'", "silent: true", "vars:", "tasks:":
				section = line
			default:
				return nil, fmt.Errorf("line %d: unexpected top-level Taskfile setting", i+1)
			}
			if sections[section] {
				return nil, fmt.Errorf("line %d: duplicate Taskfile setting", i+1)
			}
			sections[section] = true
			continue
		}
		// Task evaluates shell variables globally, including for tasks that
		// do not reference them. Allow only existing names and literal values.
		if section == "vars:" && !literalTaskVar.MatchString(line) {
			return nil, fmt.Errorf("line %d: expected a literal global Taskfile variable", i+1)
		}
		if section != "tasks:" {
			continue
		}
		if count > 0 && strings.HasPrefix(line, "    ") {
			continue
		}

		match := taskHeader.FindStringSubmatch(line)
		if match == nil {
			return nil, fmt.Errorf("line %d: expected a plain block-style task definition", i+1)
		}
		save(i)
		name, start = match[1], i
		// The guarded tasks come first so a preceding task cannot make a
		// line that looks like a task header part of a multiline YAML scalar.
		if count < len(npmReleaseTasks) && name != npmReleaseTasks[count] {
			return nil, fmt.Errorf("line %d: expected leading npm release task %s", i+1, npmReleaseTasks[count])
		}
		count++
		if _, exists := definitions[name]; exists {
			return nil, fmt.Errorf("line %d: duplicate task %s", i+1, name)
		}
	}
	save(len(lines))
	return definitions, nil
}
