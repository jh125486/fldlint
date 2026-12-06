package releasecheck

import (
	_ "embed"
	"fmt"
	"regexp"
	"strings"

	"github.com/jh125486/fldlint/tools/internal/automerge"
)

// npmWorkflow is the reviewable allowlist for the complete workflow. Keep it
// in sync with release-npm.yml when intentionally changing the release jobs.
//
//go:embed testdata/release-npm.yml
var npmWorkflow string

var releaseTask = regexp.MustCompile(`^task release:npm:[a-z-]+$`)

// CheckNPMWorkflow guards the workflow's entire structure, including its
// permissions, checkout and verification order, task-only steps and handoff.
// The shared workflow reader rejects YAML constructs outside its whitelist.
func CheckNPMWorkflow(workflow, ci string) error {
	lines, err := automerge.Read(workflow)
	if err != nil {
		return err
	}
	for _, line := range lines {
		if line.Key == "run" && !releaseTask.MatchString(line.Value) {
			return fmt.Errorf("line %d: run must be a single release:npm task call", line.Num)
		}
	}
	canonical, facts, err := automerge.Canonical(workflow)
	if err != nil {
		return err
	}
	if canonical != npmWorkflow {
		return fmt.Errorf("workflow differs from the expected release-npm.yml structure")
	}

	for _, pin := range facts.Pins {
		// Download is pinned by Canonical and must match the Dependabot
		// workflow, whose guard uses release-npm.yml as its pin source.
		if pin.Action == "actions/download-artifact" {
			continue
		}
		ref := fmt.Sprintf("uses: %s@%s # %s", pin.Action, pin.SHA, pin.Version)
		if !strings.Contains(ci, ref+"\n") {
			return fmt.Errorf("%s pin must match ci.yml", pin.Action)
		}
	}
	version := "          version: " + facts.TaskVersion + "\n"
	if strings.Count(workflow, version) != 2 || !strings.Contains(ci, version) {
		return fmt.Errorf("both Task versions must match ci.yml")
	}
	return nil
}
