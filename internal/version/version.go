package version

import "fmt"

var (
	Version = "dev"
	Commit  = "unknown"
	Date    = "unknown"
)

func String() string {
	return fmt.Sprintf("dnsproxy-unlock %s\ncommit: %s\nbuilt: %s", Version, Commit, Date)
}
