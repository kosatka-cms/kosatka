package interfaces

import (
	"context"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/views"
)

// contentListSources - what views.BuildContentList reads to build a
// content View's list (its page, its preview, a contextual fragment).
func (c *DynamicContentController) contentListSources() views.ContentListSources {
	return views.ContentListSources{Types: c.contentTypeRepo, Terms: c.taxonomyService, TermCounts: c.taxonomyService,
		Files: c.fileRepo, Comments: c.commentsService, Users: c.userService, Nodes: c.nodeRepo, Logger: c.logger}
}

// termListSources - what the list of the View of terms view reads
// (views.TermListSources): contentListSources, the terms' records, their
// numbers of items and where they link.
func (c *DynamicContentController) termListSources(ctx context.Context, view entity.ViewDisplayDef) (views.TermListSources, error) {
	links, err := c.viewService.TermLinksOf(ctx, view)
	if err != nil {
		return views.TermListSources{}, err
	}
	src := views.TermListSources{ContentListSources: c.contentListSources(), Counts: c.taxonomyService, Links: links}
	if c.termFields != nil {
		src.Records = c.termFields
	}
	return src, nil
}

// resolveCarouselLinkURLs - views.CarouselLinkURLs; on failure the slides
// go without their links.
func (c *DynamicContentController) resolveCarouselLinkURLs(ctx context.Context, fieldStorageID int, nodes entity.Nodes) map[int]string {
	urls, err := views.CarouselLinkURLs(ctx, c.contentTypeRepo, fieldStorageID, nodes)
	if err != nil {
		c.LogFailure(err, "error resolving carousel link field values", "fieldStorageID", fieldStorageID)
	}
	return urls
}
