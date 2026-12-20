//go:build dbintegration

package app

import (
	"bytes"
	"context"
	"database/sql"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/internal/importer"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database"
	"github.com/kosatka-cms/kosatka/internal/modules/wordpress_import/wpimport"
	"github.com/kosatka-cms/kosatka/internal/testdb"
)

// wordpressExport - a WordPress export (WXR 1.2) of a made-up site: two
// authors (one with the email of the site's administrator), categories
// (a child, one of a non-Latin slug) and a tag, a picture, a post of the
// classic editor with WordPress's shortcodes, a plugin's, a link to
// another post and its smaller copy of the picture, its comments (an
// author's, a guest's reply, one waiting, spam, a pingback); a post of
// the block editor, a draft, a scheduled one (at future), one in the
// trash, a page and a menu item.
func wordpressExport(future time.Time) string {
	return strings.NewReplacer("{FUTURE}", future.UTC().Format("2006-01-02 15:04:05")).Replace(`<?xml version="1.0" encoding="UTF-8" ?>
<rss version="2.0" xmlns:excerpt="http://wordpress.org/export/1.2/excerpt/" xmlns:content="http://purl.org/rss/1.0/modules/content/"
	xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel>
	<title>Garden Notes</title>
	<link>https://garden.example.com</link>
	<wp:wxr_version>1.2</wp:wxr_version>
	<wp:base_site_url>https://garden.example.com</wp:base_site_url>
	<wp:base_blog_url>https://garden.example.com</wp:base_blog_url>
	<wp:author><wp:author_id>1</wp:author_id><wp:author_login><![CDATA[fern]]></wp:author_login><wp:author_email><![CDATA[fern@example.com]]></wp:author_email><wp:author_display_name><![CDATA[Fern Willow]]></wp:author_display_name></wp:author>
	<wp:author><wp:author_id>2</wp:author_id><wp:author_login><![CDATA[head]]></wp:author_login><wp:author_email><![CDATA[admin@example.com]]></wp:author_email><wp:author_display_name><![CDATA[Head Gardener]]></wp:author_display_name></wp:author>
	<wp:category><wp:term_id>2</wp:term_id><wp:category_nicename><![CDATA[vegetables]]></wp:category_nicename><wp:category_parent><![CDATA[]]></wp:category_parent><wp:cat_name><![CDATA[Vegetables]]></wp:cat_name></wp:category>
	<wp:category><wp:term_id>3</wp:term_id><wp:category_nicename><![CDATA[tomatoes]]></wp:category_nicename><wp:category_parent><![CDATA[vegetables]]></wp:category_parent><wp:cat_name><![CDATA[Tomatoes]]></wp:cat_name></wp:category>
	<wp:category><wp:term_id>4</wp:term_id><wp:category_nicename><![CDATA[%d1%81%d0%b0%d0%b4]]></wp:category_nicename><wp:category_parent><![CDATA[]]></wp:category_parent><wp:cat_name><![CDATA[Сад]]></wp:cat_name></wp:category>
	<wp:tag><wp:term_id>5</wp:term_id><wp:tag_slug><![CDATA[spring]]></wp:tag_slug><wp:tag_name><![CDATA[Spring]]></wp:tag_name></wp:tag>
	<item>
		<title><![CDATA[Seedlings]]></title>
		<link>https://garden.example.com/seedlings/</link>
		<dc:creator><![CDATA[fern]]></dc:creator>
		<content:encoded><![CDATA[]]></content:encoded>
		<wp:post_id>11</wp:post_id>
		<wp:post_date_gmt><![CDATA[2024-05-01 08:00:00]]></wp:post_date_gmt>
		<wp:status><![CDATA[inherit]]></wp:status>
		<wp:post_parent>10</wp:post_parent>
		<wp:post_type><![CDATA[attachment]]></wp:post_type>
		<wp:attachment_url><![CDATA[https://garden.example.com/wp-content/uploads/2024/05/seedlings.png]]></wp:attachment_url>
		<wp:postmeta><wp:meta_key><![CDATA[_wp_attached_file]]></wp:meta_key><wp:meta_value><![CDATA[2024/05/seedlings.png]]></wp:meta_value></wp:postmeta>
		<wp:postmeta><wp:meta_key><![CDATA[_wp_attachment_image_alt]]></wp:meta_key><wp:meta_value><![CDATA[Seedlings in a tray]]></wp:meta_value></wp:postmeta>
	</item>
	<item>
		<title><![CDATA[Lost]]></title>
		<dc:creator><![CDATA[fern]]></dc:creator>
		<wp:post_id>13</wp:post_id>
		<wp:status><![CDATA[inherit]]></wp:status>
		<wp:post_type><![CDATA[attachment]]></wp:post_type>
		<wp:attachment_url><![CDATA[https://garden.example.com/wp-content/uploads/2024/05/lost.png]]></wp:attachment_url>
		<wp:postmeta><wp:meta_key><![CDATA[_wp_attached_file]]></wp:meta_key><wp:meta_value><![CDATA[2024/05/lost.png]]></wp:meta_value></wp:postmeta>
	</item>
	<item>
		<title><![CDATA[Sowing tomatoes &amp; peppers]]></title>
		<link>https://garden.example.com/2024/05/sowing-tomatoes/</link>
		<dc:creator><![CDATA[fern]]></dc:creator>
		<content:encoded><![CDATA[Sow them <strong>early</strong>.
<!--more-->
[caption id="attachment_11" align="aligncenter" width="300"]<img src="https://garden.example.com/wp-content/uploads/2024/05/seedlings-300x200.png" alt="Seedlings in a tray" width="300" height="200" class="size-medium" /> A week old[/caption]

[gallery ids="11"]

[contact-form-7 id="5" title="Ask"]

https://www.youtube.com/watch?v=dQw4w9WgXcQ

See <a href="https://www.garden.example.com/2024/04/compost/">compost</a> and <a href="https://other.example.org/">a friend</a>.]]></content:encoded>
		<excerpt:encoded><![CDATA[]]></excerpt:encoded>
		<wp:post_id>10</wp:post_id>
		<wp:post_date_gmt><![CDATA[2024-05-06 10:00:00]]></wp:post_date_gmt>
		<wp:post_modified_gmt><![CDATA[2024-05-07 10:00:00]]></wp:post_modified_gmt>
		<wp:comment_status><![CDATA[open]]></wp:comment_status>
		<wp:post_name><![CDATA[sowing-tomatoes]]></wp:post_name>
		<wp:status><![CDATA[publish]]></wp:status>
		<wp:post_type><![CDATA[post]]></wp:post_type>
		<wp:is_sticky>1</wp:is_sticky>
		<category domain="category" nicename="tomatoes"><![CDATA[Tomatoes]]></category>
		<category domain="category" nicename="%d1%81%d0%b0%d0%b4"><![CDATA[Сад]]></category>
		<category domain="post_tag" nicename="spring"><![CDATA[Spring]]></category>
		<category domain="product_brand" nicename="acme"><![CDATA[Acme]]></category>
		<wp:postmeta><wp:meta_key><![CDATA[_thumbnail_id]]></wp:meta_key><wp:meta_value><![CDATA[11]]></wp:meta_value></wp:postmeta>
		<wp:postmeta><wp:meta_key><![CDATA[_yoast_wpseo_title]]></wp:meta_key><wp:meta_value><![CDATA[%%title%% %%sep%% %%sitename%%]]></wp:meta_value></wp:postmeta>
		<wp:postmeta><wp:meta_key><![CDATA[rank_math_title]]></wp:meta_key><wp:meta_value><![CDATA[How to sow tomatoes]]></wp:meta_value></wp:postmeta>
		<wp:postmeta><wp:meta_key><![CDATA[_yoast_wpseo_metadesc]]></wp:meta_key><wp:meta_value><![CDATA[When and how to sow tomatoes.]]></wp:meta_value></wp:postmeta>
		<wp:comment>
			<wp:comment_id>7</wp:comment_id>
			<wp:comment_author><![CDATA[Fern Willow]]></wp:comment_author>
			<wp:comment_date_gmt><![CDATA[2024-05-06 11:00:00]]></wp:comment_date_gmt>
			<wp:comment_content><![CDATA[Water them daily.]]></wp:comment_content>
			<wp:comment_approved><![CDATA[1]]></wp:comment_approved>
			<wp:comment_type><![CDATA[comment]]></wp:comment_type>
			<wp:comment_parent>0</wp:comment_parent>
			<wp:comment_user_id>1</wp:comment_user_id>
		</wp:comment>
		<wp:comment>
			<wp:comment_id>8</wp:comment_id>
			<wp:comment_author><![CDATA[Moss &amp; Co]]></wp:comment_author>
			<wp:comment_date_gmt><![CDATA[2024-05-06 12:00:00]]></wp:comment_date_gmt>
			<wp:comment_content><![CDATA[Even in May?]]></wp:comment_content>
			<wp:comment_approved><![CDATA[1]]></wp:comment_approved>
			<wp:comment_type><![CDATA[]]></wp:comment_type>
			<wp:comment_parent>7</wp:comment_parent>
			<wp:comment_user_id>0</wp:comment_user_id>
		</wp:comment>
		<wp:comment>
			<wp:comment_id>9</wp:comment_id>
			<wp:comment_author><![CDATA[Clover]]></wp:comment_author>
			<wp:comment_date_gmt><![CDATA[2024-05-06 13:00:00]]></wp:comment_date_gmt>
			<wp:comment_content><![CDATA[Waiting here.]]></wp:comment_content>
			<wp:comment_approved><![CDATA[0]]></wp:comment_approved>
		</wp:comment>
		<wp:comment>
			<wp:comment_id>14</wp:comment_id>
			<wp:comment_author><![CDATA[Cheap pills]]></wp:comment_author>
			<wp:comment_content><![CDATA[Buy now]]></wp:comment_content>
			<wp:comment_approved><![CDATA[spam]]></wp:comment_approved>
		</wp:comment>
		<wp:comment>
			<wp:comment_id>15</wp:comment_id>
			<wp:comment_author><![CDATA[Another blog]]></wp:comment_author>
			<wp:comment_content><![CDATA[Linked here.]]></wp:comment_content>
			<wp:comment_approved><![CDATA[1]]></wp:comment_approved>
			<wp:comment_type><![CDATA[pingback]]></wp:comment_type>
		</wp:comment>
	</item>
	<item>
		<title><![CDATA[Compost]]></title>
		<link>https://garden.example.com/2024/04/compost/</link>
		<dc:creator><![CDATA[head]]></dc:creator>
		<content:encoded><![CDATA[<!-- wp:paragraph -->
<p>Layers of green and brown.</p>
<!-- /wp:paragraph -->

<!-- wp:latest-posts /-->

<!-- wp:table -->
<figure class="wp-block-table"><table><tbody><tr><td>Green</td><td>Brown</td></tr></tbody></table></figure>
<!-- /wp:table -->]]></content:encoded>
		<excerpt:encoded><![CDATA[All about <em>compost</em>.]]></excerpt:encoded>
		<wp:post_id>16</wp:post_id>
		<wp:post_date_gmt><![CDATA[2024-04-02 09:00:00]]></wp:post_date_gmt>
		<wp:comment_status><![CDATA[closed]]></wp:comment_status>
		<wp:post_name><![CDATA[compost]]></wp:post_name>
		<wp:status><![CDATA[publish]]></wp:status>
		<wp:post_type><![CDATA[post]]></wp:post_type>
		<category domain="category" nicename="vegetables"><![CDATA[Vegetables]]></category>
	</item>
	<item>
		<title><![CDATA[Plans]]></title>
		<link>https://garden.example.com/?p=17</link>
		<dc:creator><![CDATA[fern]]></dc:creator>
		<content:encoded><![CDATA[Later.]]></content:encoded>
		<wp:post_id>17</wp:post_id>
		<wp:post_date_gmt><![CDATA[0000-00-00 00:00:00]]></wp:post_date_gmt>
		<wp:status><![CDATA[draft]]></wp:status>
		<wp:post_type><![CDATA[post]]></wp:post_type>
	</item>
	<item>
		<title><![CDATA[Harvest]]></title>
		<link>https://garden.example.com/?p=18</link>
		<dc:creator><![CDATA[fern]]></dc:creator>
		<content:encoded><![CDATA[Soon.]]></content:encoded>
		<wp:post_id>18</wp:post_id>
		<wp:post_date_gmt><![CDATA[{FUTURE}]]></wp:post_date_gmt>
		<wp:post_name><![CDATA[harvest]]></wp:post_name>
		<wp:status><![CDATA[future]]></wp:status>
		<wp:post_type><![CDATA[post]]></wp:post_type>
	</item>
	<item>
		<title><![CDATA[Old news]]></title>
		<wp:post_id>19</wp:post_id>
		<wp:status><![CDATA[trash]]></wp:status>
		<wp:post_type><![CDATA[post]]></wp:post_type>
	</item>
	<item>
		<title><![CDATA[About the garden]]></title>
		<link>https://garden.example.com/about/</link>
		<dc:creator><![CDATA[head]]></dc:creator>
		<content:encoded><![CDATA[We grow vegetables.]]></content:encoded>
		<wp:post_id>20</wp:post_id>
		<wp:post_date_gmt><![CDATA[2024-01-01 00:00:00]]></wp:post_date_gmt>
		<wp:comment_status><![CDATA[closed]]></wp:comment_status>
		<wp:post_name><![CDATA[about]]></wp:post_name>
		<wp:status><![CDATA[publish]]></wp:status>
		<wp:post_type><![CDATA[page]]></wp:post_type>
	</item>
	<item>
		<title><![CDATA[Home]]></title>
		<wp:post_id>21</wp:post_id>
		<wp:status><![CDATA[publish]]></wp:status>
		<wp:post_type><![CDATA[nav_menu_item]]></wp:post_type>
	</item>
</channel>
</rss>`)
}

// TestWordPressImport - "app import wordpress": a dry run changes
// nothing; the import brings the authors (one matched by email), the
// terms with their parent, the picture (one missing reported), the posts
// - their text as WordPress showed it, the site's addresses, the picture
// as the post's, SEO, scheduling, stickiness - the page, the comments (a
// guest's by name, the reply under its parent, the one waiting held),
// the redirects from the old addresses; the post's page shows it all. A
// second run brings nothing again.
func TestWordPressImport(t *testing.T) {
	testdb.Each(t, func(t *testing.T, db testdb.DB) {
		s := serveSite(t, db)
		dir := t.TempDir()
		export := filepath.Join(dir, "export.xml")
		if err := os.WriteFile(export, []byte(wordpressExport(time.Now().Add(72*time.Hour))), 0o600); err != nil {
			t.Fatal(err)
		}
		uploads := filepath.Join(dir, "uploads")
		if err := os.MkdirAll(filepath.Join(uploads, "2024", "05"), 0o755); err != nil {
			t.Fatal(err)
		}
		picture := image.NewRGBA(image.Rect(0, 0, 40, 30))
		picture.Set(1, 1, color.RGBA{R: 200, A: 255})
		var buf bytes.Buffer
		if err := png.Encode(&buf, picture); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(uploads, "2024", "05", "seedlings.png"), buf.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		client := database.ClientFor(db.DB)
		count := func(query string, args ...any) int {
			t.Helper()
			var n int
			if err := db.DB.QueryRow(db.Dialect.Rebind(query), args...).Scan(&n); err != nil {
				t.Fatalf("%s: %v", query, err)
			}
			return n
		}
		// A page of the site at the old address of the WordPress page
		// without its slash: it keeps it, no redirect hides it.
		if _, err := db.DB.Exec(db.Dialect.Rebind(`INSERT INTO nodes (type, title, slug, status, created_by, created_at, updated_at)
			VALUES ('page', 'Our story', 'about', 1, (SELECT MIN(id) FROM users), CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`)); err != nil {
			t.Fatal(err)
		}
		testdb.NodeRecords(t, db)
		nodesBefore, redirectsBefore := count(`SELECT COUNT(*) FROM nodes`), count(`SELECT COUNT(*) FROM redirects`)

		// run imports as "app import wordpress" does: an import of the
		// core, the module's source run through it.
		opts := wpimport.Options{File: export, Uploads: uploads}
		var out bytes.Buffer
		run := func(dryRun bool) (*wpimport.Report, *importer.Import) {
			t.Helper()
			out.Reset()
			imp, err := importer.New(ctx, importer.Config{Client: client, Source: wpimport.SourceName, DryRun: dryRun, Out: &out})
			if err != nil {
				t.Fatal(err)
			}
			rep, err := wpimport.Run(ctx, imp, opts)
			if err == nil {
				err = imp.Finish(ctx)
			}
			if err != nil {
				t.Fatalf("%v\n%s", err, out.String())
			}
			return rep, imp
		}
		rep, _ := run(true)
		if rep.Posts != 4 || rep.Pages != 1 || rep.Files != 1 || len(rep.Missing) != 1 || rep.Comments != 3 ||
			rep.Scheduled != 1 || rep.Drafts != 1 || rep.PendingComments != 1 ||
			rep.Shortcodes["contact-form-7"] != 1 || rep.OtherTypes["nav_menu_item"] != 1 || rep.OtherStatuses["trash"] != 1 {
			t.Errorf("dry run report: %+v", rep)
		}
		if n := count(`SELECT COUNT(*) FROM nodes`); n != nodesBefore {
			t.Errorf("the dry run created %d nodes", n-nodesBefore)
		}

		rep, imp := run(false)
		added, skipped := imp.Redirects()
		if rep.Users != 1 || rep.UsersMatched != 1 || rep.Terms != 4 || rep.Files != 1 || len(rep.Missing) != 1 ||
			rep.Posts != 4 || rep.Pages != 1 || rep.Scheduled != 1 || rep.Drafts != 1 || rep.Comments != 3 ||
			rep.PendingComments != 1 || rep.SpamComments != 1 || rep.Pingbacks != 1 ||
			rep.OtherTaxonomies["product_brand"] != 1 || rep.DynamicBlocks["latest-posts"] != 1 || !rep.FormatCreated ||
			added != count(`SELECT COUNT(*) FROM redirects`)-redirectsBefore || strings.Join(skipped, " ") != "/about" {
			t.Errorf("report (redirects %d, skipped %v):\n%s", added, skipped, out.String())
		}

		node := func(title string) (id, status int, slug string, sticky bool, publishOn sql.NullTime, mode string) {
			t.Helper()
			if err := db.DB.QueryRow(db.Dialect.Rebind(`SELECT id, status, slug, sticky, publish_on, comment_mode FROM nodes WHERE title = ?`), title).
				Scan(&id, &status, &slug, &sticky, &publishOn, &mode); err != nil {
				t.Fatalf("node %q: %v", title, err)
			}
			return
		}
		postID, status, postSlug, sticky, _, mode := node("Sowing tomatoes & peppers")
		if status != 1 || !sticky || mode != "open" || !strings.HasSuffix(postSlug, "sowing-tomatoes") {
			t.Errorf("the post: status %d, sticky %v, comments %s, slug %s", status, sticky, mode, postSlug)
		}
		if _, status, _, _, publishOn, _ := node("Harvest"); status != 0 || !publishOn.Valid {
			t.Errorf("the scheduled post: status %d, publish_on %v", status, publishOn)
		}
		if _, status, _, _, _, _ := node("Plans"); status != 0 {
			t.Errorf("the draft published")
		}
		_, _, compostSlug, _, _, mode := node("Compost")
		if mode != "hidden" {
			t.Errorf("the post with comments closed and none: comments %s, want hidden", mode)
		}
		_, status, aboutSlug, _, _, _ := node("About the garden")
		if status != 1 {
			t.Errorf("the page unpublished")
		}
		if n := count(`SELECT COUNT(*) FROM nodes WHERE title IN ('Old news', 'Home')`); n != 0 {
			t.Errorf("the trash or a menu item imported: %d", n)
		}

		var body string
		if err := db.DB.QueryRow(db.Dialect.Rebind(`SELECT value FROM field_value_text WHERE record_id = ?`), postID).Scan(&body); err != nil {
			t.Fatal(err)
		}
		newPicture := "/uploads/content/images/wordpress/2024/05/seedlings.png"
		for _, want := range []string{"<p>Sow them <strong>early</strong>.</p>\n<!--break-->", `<figure><img src="` + newPicture + `"`, "<figcaption>A week old</figcaption>",
			"[contact-form-7 id=", "<p>https://www.youtube.com/watch?v=dQw4w9WgXcQ</p>",
			`<a href="/2024/04/compost/"`, `<a href="https://other.example.org/"`} {
			if !strings.Contains(body, want) {
				t.Errorf("the text has no %s:\n%s", want, body)
			}
		}
		if strings.Contains(body, "garden.example.com") || strings.Contains(body, "srcset") {
			t.Errorf("the text keeps the old site's address:\n%s", body)
		}
		if n := count(`SELECT COUNT(*) FROM field_value_file fv JOIN files f ON f.id = fv.file_id WHERE fv.record_id = ? AND f.alt = 'Seedlings in a tray'`, postID); n != 1 {
			t.Errorf("the post's picture: %d", n)
		}
		if n := count(`SELECT COUNT(*) FROM page_seo WHERE nid = ? AND title = 'How to sow tomatoes' AND description = 'When and how to sow tomatoes.'`, postID); n != 1 {
			t.Errorf("the post's SEO (Rank Math's title, Yoast's description; Yoast's template skipped)")
		}
		if n := count(`SELECT COUNT(*) FROM page_seo s JOIN nodes n ON n.id = s.nid WHERE n.title = 'Compost' AND s.description = 'All about compost.'`); n != 1 {
			t.Errorf("the excerpt as the description")
		}

		if n := count(`SELECT COUNT(*) FROM taxonomy_term_data t JOIN taxonomy_vocabulary v ON v.id = t.vid
			WHERE v.slug = 'category' AND t.slug = 'category/tomatoes' AND t.parent_id = (SELECT id FROM taxonomy_term_data WHERE slug = 'category/vegetables')`); n != 1 {
			t.Errorf("the category with its parent")
		}
		if n := count(`SELECT COUNT(*) FROM taxonomy_term_data WHERE name = 'Сад' AND slug = 'category/sad'`); n != 1 {
			t.Errorf("the category of a non-Latin slug")
		}
		if n := count(`SELECT COUNT(*) FROM taxonomy_index WHERE nid = ?`, postID); n != 3 {
			t.Errorf("the post's terms in the taxonomy index: %d, want 3", n)
		}

		var guest, guestBy, parentPath, replyPath string
		var guestUser sql.NullInt64
		if err := db.DB.QueryRow(db.Dialect.Rebind(`SELECT c.author_name, c.created_by, p.path, c.path, COALESCE(u.username, '') FROM comments c
			JOIN comments p ON p.id = c.parent_id LEFT JOIN users u ON u.id = p.created_by WHERE c.nid = ?`), postID).
			Scan(&guest, &guestUser, &parentPath, &replyPath, &guestBy); err != nil {
			t.Fatal(err)
		}
		if guest != "Moss & Co" || guestUser.Valid || guestBy != "Fern Willow" || !strings.HasPrefix(replyPath, parentPath+"/") {
			t.Errorf("the guest's reply: %q by account %v under %q's comment, path %s (parent %s)", guest, guestUser, guestBy, replyPath, parentPath)
		}
		if n := count(`SELECT COUNT(*) FROM comments WHERE nid = ? AND status = 0 AND author_name = 'Clover'`, postID); n != 1 {
			t.Errorf("the comment waiting for approval")
		}

		for _, r := range []struct{ from, to string }{
			{"2024/05/sowing-tomatoes/", "/" + postSlug}, {"2024/05/sowing-tomatoes", "/" + postSlug},
			{"2024/04/compost/", "/" + compostSlug}, {"about/", "/" + aboutSlug},
			// The terms' WordPress addresses: a child category's with its
			// parent's slug too, a non-Latin slug decoded.
			{"category/vegetables/", "/category/vegetables"}, {"category/tomatoes/", "/category/tomatoes"},
			{"category/vegetables/tomatoes/", "/category/tomatoes"}, {"category/vegetables/tomatoes", "/category/tomatoes"},
			{"category/сад/", "/category/sad"}, {"category/сад", "/category/sad"}, {"tag/spring/", "/tag/spring"},
		} {
			if n := count(`SELECT COUNT(*) FROM redirects WHERE from_path = ? AND to_path = ?`, r.from, r.to); n != 1 {
				t.Errorf("no redirect %s → %s", r.from, r.to)
			}
		}

		if n := count(`SELECT COUNT(*) FROM redirects WHERE from_path = 'about'`); n != 0 {
			t.Error("a redirect hides the site's page at /about")
		}
		// No redirect from a term's own address here: it would loop.
		if n := count(`SELECT COUNT(*) FROM redirects WHERE CONCAT('/', from_path) = to_path`); n != 0 {
			t.Errorf("%d redirects to themselves", n)
		}

		code, page := s.get("/" + postSlug)
		if code != 200 {
			t.Fatalf("the post's page: %d", code)
		}
		for _, want := range []string{"Sow them", "A week old", "Water them daily.", "Moss &amp; Co", "Fern Willow", "Tomatoes", "Spring"} {
			if !strings.Contains(page, want) {
				t.Errorf("the post's page has no %q", want)
			}
		}
		// The site's copy of the picture of the text's size: made off the
		// page, so a later showing has it (the first shows the original).
		preview := "/content/images/wordpress/2024/05/seedlings-300x200."
		for deadline := time.Now().Add(10 * time.Second); !strings.Contains(page, preview) && time.Now().Before(deadline); {
			time.Sleep(100 * time.Millisecond)
			_, page = s.get("/" + postSlug)
		}
		if !strings.Contains(page, preview) {
			t.Errorf("the post's page has no %q", preview)
		}
		if strings.Contains(page, "Waiting here.") {
			t.Error("the post's page shows the comment waiting for approval")
		}
		if code, _ := s.get(newPicture); code != 200 {
			t.Errorf("the picture: %d", code)
		}
		if code, page := s.get("/" + compostSlug); code != 200 || !strings.Contains(page, "<td>Green</td>") {
			t.Errorf("the block editor's post: %d, its table kept: %v", code, strings.Contains(page, "<td>Green</td>"))
		}

		nodes, comments := count(`SELECT COUNT(*) FROM nodes`), count(`SELECT COUNT(*) FROM comments`)
		rep, imp = run(false)
		if added, _ := imp.Redirects(); added != 0 {
			t.Errorf("the second run added %d redirects", added)
		}
		if rep.Posts != 0 || rep.Comments != 0 || rep.Files != 0 || rep.Users != 0 || rep.Terms != 0 || rep.Earlier == 0 {
			t.Errorf("the second run: %+v", rep)
		}
		if count(`SELECT COUNT(*) FROM nodes`) != nodes || count(`SELECT COUNT(*) FROM comments`) != comments {
			t.Error("the second run brought the content again")
		}
		s.checkLog()
	})
}
