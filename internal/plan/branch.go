package plan

import (
	"path/filepath"
	"strings"
	"time"
)

func BranchName(prefix string, slug string) string {
	prefix = strings.Trim(prefix, "/")
	slug = strings.Trim(slug, "/")
	if prefix == "" || strings.HasPrefix(slug, prefix+"/") {
		return slug
	}
	return prefix + "/" + slug
}

func WorktreePath(root string, branch string) string {
	parts := append([]string{root}, strings.Split(strings.Trim(branch, "/"), "/")...)
	return filepath.Join(parts...)
}

func ExistingBranchVariant(branch string, now time.Time) string {
	return branch + "." + now.UTC().Format("20060102-150405")
}
