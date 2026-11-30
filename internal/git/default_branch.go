package git

import "strings"

type DefaultBranch struct {
	Branch               string
	RequiresConfirmation bool
}

func DetectDefaultBranch(refs []string, remoteHead string, providerDefault string) DefaultBranch {
	refSet := map[string]bool{}
	for _, ref := range refs {
		refSet[branchFromRemoteRef(ref)] = true
	}

	for _, candidate := range []string{"main", "master"} {
		if refSet[candidate] {
			return DefaultBranch{Branch: candidate}
		}
	}

	if branch := branchFromRemoteRef(remoteHead); branch != "" {
		return DefaultBranch{
			Branch:               branch,
			RequiresConfirmation: !isConventionalDefault(branch),
		}
	}

	if providerDefault != "" {
		return DefaultBranch{
			Branch:               providerDefault,
			RequiresConfirmation: !isConventionalDefault(providerDefault),
		}
	}

	for _, ref := range refs {
		if branch := branchFromRemoteRef(ref); branch != "" {
			return DefaultBranch{
				Branch:               branch,
				RequiresConfirmation: !isConventionalDefault(branch),
			}
		}
	}

	return DefaultBranch{Branch: "main"}
}

func branchFromRemoteRef(ref string) string {
	ref = strings.TrimSpace(ref)
	ref = strings.TrimPrefix(ref, "refs/remotes/origin/")
	ref = strings.TrimPrefix(ref, "refs/heads/")
	if strings.Contains(ref, "/") {
		return ""
	}
	return ref
}

func isConventionalDefault(branch string) bool {
	return branch == "main" || branch == "master"
}
