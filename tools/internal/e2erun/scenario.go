package e2erun

import (
	"encoding/json"
	"fmt"
	"os"
)

// Scenario is e2e/<lang>/<name>/scenario.json (see docs/e2e.md).
type Scenario struct {
	Description string `json:"description"`
	ProjectFrom string `json:"projectFrom"`
	Git         bool   `json:"git"`
	Steps       []Step `json:"steps"`
}

// Step is one step of a scenario.
type Step struct {
	Name              string      `json:"name"`
	Run               []string    `json:"run"`
	Exit              *int        `json:"exit"`
	AnyExit           []int       `json:"anyExit"`
	Edit              []Edit      `json:"edit"`
	StdinFrom         string      `json:"stdinFrom"`
	Tree              string      `json:"tree"`
	Contains          []string    `json:"contains"`
	NoRecord          bool        `json:"noRecord"`
	SortLines         bool        `json:"sortLines"`
	Scrub             [][2]string `json:"scrub"`
	SameOutputAs      string      `json:"sameOutputAs"`
	SameFingerprintAs string      `json:"sameFingerprintsAs"`
	WriteBaseline     string      `json:"writeBaseline"`
	Patch             string      `json:"patch"`
	Capture           string      `json:"capture"`
}

// Edit prepends text to a project file before a step runs.
type Edit struct {
	File    string `json:"file"`
	Prepend string `json:"prepend"`
}

// LoadScenario reads and parses a scenario.json file.
func LoadScenario(path string) (*Scenario, error) {
	data, err := os.ReadFile(path) //nolint:gosec // G304: scenario files under the repository
	if err != nil {
		return nil, err
	}
	var sc Scenario
	if err := json.Unmarshal(data, &sc); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &sc, nil
}
