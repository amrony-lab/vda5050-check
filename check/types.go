// Package check validates VDA 5050 messages against the official JSON
// schemas and against the protocol rules a schema cannot express.
package check

import (
	"fmt"

	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

var printer = message.NewPrinter(language.English)

// Level is how serious a finding is.
type Level string

const (
	// Error breaks the schema or a rule the standard states as "must".
	Error Level = "error"
	// Warning is allowed by the schema but likely to confuse a robot or
	// fleet manager, or breaks a rule the standard states as "should".
	Warning Level = "warning"
)

// Finding is one problem in one message.
type Finding struct {
	Level   Level  `json:"level"`
	Rule    string `json:"rule"`
	Path    string `json:"path"`
	Message string `json:"message"`
}

func (f Finding) String() string {
	return fmt.Sprintf("%-7s %-22s %-28s %s", f.Level, f.Rule, f.Path, f.Message)
}

// Result is the outcome of checking one message.
type Result struct {
	Source   string    `json:"source"`
	Topic    string    `json:"topic"`
	Version  string    `json:"version"`
	Findings []Finding `json:"findings"`
}

// Errors counts the findings at Error level.
func (r Result) Errors() int {
	n := 0
	for _, f := range r.Findings {
		if f.Level == Error {
			n++
		}
	}
	return n
}

// Warnings counts the findings at Warning level.
func (r Result) Warnings() int { return len(r.Findings) - r.Errors() }
