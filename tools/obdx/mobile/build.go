// build.go: the stamp that says which obdx source this Go core was built from. build-core.sh links the values in
// (core-stamp.sh makes them); a core built any other way reports "unknown". The stamp is shown on the logger's screen,
// logged at start, and written to the database as a "build" marker at each start, so a recording says which code
// made it. The source hash covers only the files the core is built from, so a change elsewhere in obdx does not make
// the phone look out of date.
package mobile

import "fmt"

var (
	buildSrc    = "unknown" // hash of the source files (core-stamp.sh --hash)
	buildCommit = "unknown" // git commit the tree was at, +dirty when it had uncommitted changes
	buildTime   = "unknown" // when the core was built (UTC)
)

// Build is the stamp of this core: "src <hash>, commit <commit>, built <time>".
func Build() string {
	return fmt.Sprintf("src %s, commit %s, built %s", buildSrc, buildCommit, buildTime)
}
