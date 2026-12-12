package actionlog

import (
	"context"

	"github.com/kosatka-cms/kosatka/modulekit"
)

// dashboardSize - the entries of the Overview's block.
const dashboardSize = 5

// dashboardRows - the newest entries for the admin's Overview
// (modulekit.AddDashboardBlock), as the log shows them (rowsOf).
func dashboardRows(repo *Repo, types modulekit.ContentTypeService) func(ctx context.Context) (any, error) {
	return func(ctx context.Context) (any, error) {
		entries, _, err := repo.List(ctx, Filter{}, dashboardSize, 0)
		if err != nil {
			return nil, err
		}
		return rowsOf(ctx, entries, types), nil
	}
}
