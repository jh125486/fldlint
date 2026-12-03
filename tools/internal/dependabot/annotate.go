// Package dependabot holds the two verifiers the privileged Dependabot
// auto-merge job runs before it arms auto-merge: every commit of the pull
// request must be a verified Dependabot commit (verify-pr-commits), and every
// action pin the pull request adds must match its upstream tag
// (verify-action-pins). Both fail closed: any doubt is a problem, and a problem
// is an exit status of 1.
package dependabot

import (
	"fmt"
	"io"
	"strings"
)

// annotationEscaper keeps a message on one line. Text from the pull request or
// from the GitHub API reaches these messages, and a raw line break would let it
// start a second workflow command (`::set-env`, `::add-mask`, ...) in the log.
// Only the line breaks are escaped, so a message without one is printed
// exactly as the Node verifiers printed it.
var annotationEscaper = strings.NewReplacer("\r", "%0D", "\n", "%0A")

// writeProblems prints one `::error::` annotation per problem.
func writeProblems(w io.Writer, problems []string) {
	for _, p := range problems {
		_, _ = fmt.Fprintf(w, "::error::%s\n", annotationEscaper.Replace(p))
	}
}
