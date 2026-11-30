package plan

import "path/filepath"

type MainLayout string

const (
	MainLayoutCurrent   MainLayout = "current"
	MainLayoutDedicated MainLayout = "dedicated"
)

type MainLayoutDecision struct {
	MainPath     string
	RequiresMove bool
}

func PlanMainLayout(currentCheckout string, layout MainLayout) MainLayoutDecision {
	if layout == MainLayoutDedicated {
		return MainLayoutDecision{
			MainPath:     filepath.Join(filepath.Dir(currentCheckout), "main"),
			RequiresMove: true,
		}
	}

	return MainLayoutDecision{MainPath: currentCheckout}
}
