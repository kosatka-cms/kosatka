package wxr

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// export - an export in WXR 1.2 the way WordPress writes it, with what
// real ones carry: an atom:link in the channel, a control character, an
// HTML entity outside CDATA, a draft never published, a category and a
// tag written again as wp:term (WordPress 6.x-7.x).
const export = `<?xml version="1.0" encoding="UTF-8" ?>
<rss version="2.0"
	xmlns:excerpt="http://wordpress.org/export/1.2/excerpt/"
	xmlns:content="http://purl.org/rss/1.0/modules/content/"
	xmlns:wfw="http://wellformedweb.org/CommentAPI/"
	xmlns:dc="http://purl.org/dc/elements/1.1/"
	xmlns:atom="http://www.w3.org/2005/Atom"
	xmlns:wp="http://wordpress.org/export/1.2/"
>
<channel>
	<title>Garden Notes</title>
	<atom:link href="https://garden.example.com/feed/" rel="self" type="application/rss+xml" />
	<link>https://garden.example.com</link>
	<description>Seeds &amp; soil</description>
	<pubDate>Mon, 06 May 2024 10:00:00 +0000</pubDate>
	<language>en-US</language>
	<wp:wxr_version>1.2</wp:wxr_version>
	<wp:base_site_url>https://garden.example.com</wp:base_site_url>
	<wp:base_blog_url>https://garden.example.com</wp:base_blog_url>
	<wp:author><wp:author_id>1</wp:author_id><wp:author_login><![CDATA[fern]]></wp:author_login><wp:author_email><![CDATA[fern@example.com]]></wp:author_email><wp:author_display_name><![CDATA[Fern Willow]]></wp:author_display_name><wp:author_first_name><![CDATA[Fern]]></wp:author_first_name><wp:author_last_name><![CDATA[Willow]]></wp:author_last_name></wp:author>
	<wp:category><wp:term_id>2</wp:term_id><wp:category_nicename><![CDATA[vegetables]]></wp:category_nicename><wp:category_parent><![CDATA[]]></wp:category_parent><wp:cat_name><![CDATA[Vegetables]]></wp:cat_name></wp:category>
	<wp:category><wp:term_id>3</wp:term_id><wp:category_nicename><![CDATA[tomatoes]]></wp:category_nicename><wp:category_parent><![CDATA[vegetables]]></wp:category_parent><wp:cat_name><![CDATA[Tomatoes]]></wp:cat_name><wp:category_description><![CDATA[Red ones]]></wp:category_description></wp:category>
	<wp:tag><wp:term_id>4</wp:term_id><wp:tag_slug><![CDATA[spring]]></wp:tag_slug><wp:tag_name><![CDATA[Spring]]></wp:tag_name></wp:tag>
	<wp:term><wp:term_id>3</wp:term_id><wp:term_taxonomy><![CDATA[category]]></wp:term_taxonomy><wp:term_slug><![CDATA[tomatoes]]></wp:term_slug><wp:term_parent><![CDATA[vegetables]]></wp:term_parent><wp:term_name><![CDATA[Tomatoes]]></wp:term_name><wp:term_description><![CDATA[Red ones]]></wp:term_description></wp:term>
	<wp:term><wp:term_id>4</wp:term_id><wp:term_taxonomy><![CDATA[post_tag]]></wp:term_taxonomy><wp:term_slug><![CDATA[spring]]></wp:term_slug><wp:term_name><![CDATA[Spring]]></wp:term_name><wp:term_description><![CDATA[The season]]></wp:term_description></wp:term>
	<wp:term><wp:term_id>5</wp:term_id><wp:term_taxonomy><![CDATA[nav_menu]]></wp:term_taxonomy><wp:term_slug><![CDATA[main]]></wp:term_slug><wp:term_name><![CDATA[Main]]></wp:term_name></wp:term>
	<generator>https://wordpress.org/?v=6.5</generator>
	<item>
		<title><![CDATA[Sowing tomatoes]]></title>
		<link>https://garden.example.com/2024/05/sowing-tomatoes/</link>
		<pubDate>Mon, 06 May 2024 10:00:00 +0000</pubDate>
		<dc:creator><![CDATA[fern]]></dc:creator>
		<guid isPermaLink="false">https://garden.example.com/?p=10</guid>
		<description></description>
		<content:encoded><![CDATA[First line.` + "\x01" + `

Second paragraph.]]></content:encoded>
		<excerpt:encoded><![CDATA[About sowing.]]></excerpt:encoded>
		<wp:post_id>10</wp:post_id>
		<wp:post_date><![CDATA[2024-05-06 13:00:00]]></wp:post_date>
		<wp:post_date_gmt><![CDATA[2024-05-06 10:00:00]]></wp:post_date_gmt>
		<wp:post_modified><![CDATA[2024-05-07 13:00:00]]></wp:post_modified>
		<wp:post_modified_gmt><![CDATA[2024-05-07 10:00:00]]></wp:post_modified_gmt>
		<wp:comment_status><![CDATA[open]]></wp:comment_status>
		<wp:ping_status><![CDATA[open]]></wp:ping_status>
		<wp:post_name><![CDATA[sowing-tomatoes]]></wp:post_name>
		<wp:status><![CDATA[publish]]></wp:status>
		<wp:post_parent>0</wp:post_parent>
		<wp:menu_order>0</wp:menu_order>
		<wp:post_type><![CDATA[post]]></wp:post_type>
		<wp:post_password><![CDATA[]]></wp:post_password>
		<wp:is_sticky>1</wp:is_sticky>
		<category domain="category" nicename="tomatoes"><![CDATA[Tomatoes]]></category>
		<category domain="post_tag" nicename="spring"><![CDATA[Spring]]></category>
		<wp:postmeta><wp:meta_key><![CDATA[_thumbnail_id]]></wp:meta_key><wp:meta_value><![CDATA[11]]></wp:meta_value></wp:postmeta>
		<wp:comment>
			<wp:comment_id>7</wp:comment_id>
			<wp:comment_author><![CDATA[Moss]]></wp:comment_author>
			<wp:comment_author_email><![CDATA[moss@example.com]]></wp:comment_author_email>
			<wp:comment_author_url>https://moss.example.com</wp:comment_author_url>
			<wp:comment_author_IP><![CDATA[192.0.2.1]]></wp:comment_author_IP>
			<wp:comment_date><![CDATA[2024-05-06 14:00:00]]></wp:comment_date>
			<wp:comment_date_gmt><![CDATA[2024-05-06 11:00:00]]></wp:comment_date_gmt>
			<wp:comment_content><![CDATA[When do they sprout?]]></wp:comment_content>
			<wp:comment_approved><![CDATA[1]]></wp:comment_approved>
			<wp:comment_type><![CDATA[comment]]></wp:comment_type>
			<wp:comment_parent>0</wp:comment_parent>
			<wp:comment_user_id>0</wp:comment_user_id>
			<wp:commentmeta><wp:meta_key><![CDATA[rating]]></wp:meta_key><wp:meta_value><![CDATA[5]]></wp:meta_value></wp:commentmeta>
		</wp:comment>
		<wp:comment>
			<wp:comment_id>8</wp:comment_id>
			<wp:comment_author><![CDATA[Fern Willow]]></wp:comment_author>
			<wp:comment_date_gmt><![CDATA[2024-05-06 12:00:00]]></wp:comment_date_gmt>
			<wp:comment_content><![CDATA[In a week.]]></wp:comment_content>
			<wp:comment_approved><![CDATA[1]]></wp:comment_approved>
			<wp:comment_type><![CDATA[]]></wp:comment_type>
			<wp:comment_parent>7</wp:comment_parent>
			<wp:comment_user_id>1</wp:comment_user_id>
		</wp:comment>
		<wp:comment>
			<wp:comment_id>9</wp:comment_id>
			<wp:comment_author><![CDATA[Another blog]]></wp:comment_author>
			<wp:comment_content><![CDATA[Linked here.]]></wp:comment_content>
			<wp:comment_approved><![CDATA[spam]]></wp:comment_approved>
			<wp:comment_type><![CDATA[pingback]]></wp:comment_type>
		</wp:comment>
	</item>
	<item>
		<title>Seedlings &nbsp;tray</title>
		<link>https://garden.example.com/seedlings/</link>
		<dc:creator><![CDATA[fern]]></dc:creator>
		<content:encoded><![CDATA[]]></content:encoded>
		<excerpt:encoded><![CDATA[Leaves]]></excerpt:encoded>
		<wp:post_id>11</wp:post_id>
		<wp:post_date_gmt><![CDATA[2024-05-01 08:00:00]]></wp:post_date_gmt>
		<wp:post_name><![CDATA[seedlings]]></wp:post_name>
		<wp:status><![CDATA[inherit]]></wp:status>
		<wp:post_parent>10</wp:post_parent>
		<wp:post_type><![CDATA[attachment]]></wp:post_type>
		<wp:attachment_url><![CDATA[https://garden.example.com/wp-content/uploads/2024/05/seedlings.jpg]]></wp:attachment_url>
		<wp:postmeta><wp:meta_key><![CDATA[_wp_attached_file]]></wp:meta_key><wp:meta_value><![CDATA[2024/05/seedlings.jpg]]></wp:meta_value></wp:postmeta>
		<wp:postmeta><wp:meta_key><![CDATA[_wp_attachment_image_alt]]></wp:meta_key><wp:meta_value><![CDATA[Seedlings in a tray]]></wp:meta_value></wp:postmeta>
	</item>
	<item>
		<title><![CDATA[Plans]]></title>
		<link>https://garden.example.com/?p=12</link>
		<pubDate>Mon, 30 Nov -0001 00:00:00 +0000</pubDate>
		<content:encoded><![CDATA[Later.]]></content:encoded>
		<wp:post_id>12</wp:post_id>
		<wp:post_date><![CDATA[2024-06-01 09:30:00]]></wp:post_date>
		<wp:post_date_gmt><![CDATA[0000-00-00 00:00:00]]></wp:post_date_gmt>
		<wp:status><![CDATA[draft]]></wp:status>
		<wp:post_type><![CDATA[page]]></wp:post_type>
		<wp:menu_order>3</wp:menu_order>
	</item>
</channel>
</rss>`

func TestRead(t *testing.T) {
	var items []Item
	site, err := Read(strings.NewReader(export), func(it Item) error {
		items = append(items, it)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if site.Title != "Garden Notes" || site.Link != "https://garden.example.com" || site.Description != "Seeds & soil" ||
		site.Language != "en-US" || site.Version != "1.2" || site.BaseBlogURL != "https://garden.example.com" {
		t.Errorf("site: %+v", site)
	}
	if len(site.Authors) != 1 || site.Authors[0] != (Author{ID: 1, Login: "fern", Email: "fern@example.com", DisplayName: "Fern Willow", FirstName: "Fern", LastName: "Willow"}) {
		t.Errorf("authors: %+v", site.Authors)
	}
	wantTerms := []Term{
		{ID: 2, Taxonomy: TaxonomyCategory, Slug: "vegetables", Name: "Vegetables"},
		{ID: 3, Taxonomy: TaxonomyCategory, Slug: "tomatoes", Parent: "vegetables", Name: "Tomatoes", Description: "Red ones"},
		// Its description from its second entry (wp:term).
		{ID: 4, Taxonomy: TaxonomyTag, Slug: "spring", Name: "Spring", Description: "The season"},
		{ID: 5, Taxonomy: "nav_menu", Slug: "main", Name: "Main"},
	}
	if len(site.Terms) != len(wantTerms) {
		t.Fatalf("terms: %+v", site.Terms)
	}
	for i := range wantTerms {
		if site.Terms[i] != wantTerms[i] {
			t.Errorf("term %d: %+v, want %+v", i, site.Terms[i], wantTerms[i])
		}
	}
	if len(items) != 3 {
		t.Fatalf("%d items", len(items))
	}

	post := items[0]
	if post.ID != 10 || post.Type != "post" || post.Title != "Sowing tomatoes" || post.Name != "sowing-tomatoes" ||
		post.Status != "publish" || post.CommentStatus != "open" || !post.Sticky || post.Creator != "fern" ||
		post.Link != "https://garden.example.com/2024/05/sowing-tomatoes/" {
		t.Errorf("post: %+v", post)
	}
	if post.Content != "First line.\n\nSecond paragraph." || post.Excerpt != "About sowing." {
		t.Errorf("post's text: %q, excerpt %q", post.Content, post.Excerpt)
	}
	if !post.Date.Equal(time.Date(2024, 5, 6, 10, 0, 0, 0, time.UTC)) || !post.Modified.Equal(time.Date(2024, 5, 7, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("post's dates: %v, %v", post.Date, post.Modified)
	}
	if len(post.Terms) != 2 || post.Terms[0] != (ItemTerm{Taxonomy: TaxonomyCategory, Slug: "tomatoes", Name: "Tomatoes"}) ||
		post.Terms[1] != (ItemTerm{Taxonomy: TaxonomyTag, Slug: "spring", Name: "Spring"}) {
		t.Errorf("post's terms: %+v", post.Terms)
	}
	if post.MetaValue("_thumbnail_id") != "11" || post.MetaValue("missing") != "" {
		t.Errorf("post's meta: %+v", post.Meta)
	}
	if len(post.Comments) != 3 {
		t.Fatalf("comments: %+v", post.Comments)
	}
	guest, reply, ping := post.Comments[0], post.Comments[1], post.Comments[2]
	if guest.ID != 7 || guest.Author != "Moss" || guest.AuthorEmail != "moss@example.com" || guest.AuthorURL != "https://moss.example.com" ||
		guest.Content != "When do they sprout?" || guest.Approved != "1" || !guest.IsComment() || guest.UserID != 0 ||
		!guest.Date.Equal(time.Date(2024, 5, 6, 11, 0, 0, 0, time.UTC)) || len(guest.Meta) != 1 || guest.Meta[0] != (Meta{Key: "rating", Value: "5"}) {
		t.Errorf("guest's comment: %+v", guest)
	}
	if reply.Parent != 7 || reply.UserID != 1 || !reply.IsComment() {
		t.Errorf("the reply: %+v", reply)
	}
	if ping.IsComment() || ping.Approved != "spam" || !ping.Date.IsZero() {
		t.Errorf("the pingback: %+v", ping)
	}

	att := items[1]
	if att.Type != "attachment" || att.Parent != 10 || att.AttachmentURL != "https://garden.example.com/wp-content/uploads/2024/05/seedlings.jpg" ||
		att.MetaValue("_wp_attached_file") != "2024/05/seedlings.jpg" || att.MetaValue("_wp_attachment_image_alt") != "Seedlings in a tray" {
		t.Errorf("attachment: %+v", att)
	}
	if att.Title != "Seedlings  tray" {
		t.Errorf("an entity outside CDATA: %q", att.Title)
	}

	draft := items[2]
	if draft.Type != "page" || draft.Status != "draft" || draft.MenuOrder != 3 ||
		!draft.Date.Equal(time.Date(2024, 6, 1, 9, 30, 0, 0, time.UTC)) || !draft.Modified.IsZero() {
		t.Errorf("draft: %+v", draft)
	}
}

func TestReadStopsAtTheFunctionsError(t *testing.T) {
	stop := errors.New("stop")
	n := 0
	_, err := Read(strings.NewReader(export), func(Item) error {
		n++
		return stop
	})
	if !errors.Is(err, stop) || n != 1 {
		t.Errorf("err %v after %d items", err, n)
	}
}

func TestReadRefusesWhatIsNotAnExport(t *testing.T) {
	for name, in := range map[string]string{
		"an RSS feed": `<?xml version="1.0"?><rss version="2.0"><channel><title>News</title><item><title>A</title></item></channel></rss>`,
		"not XML":     "title,link\nA,B\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Read(strings.NewReader(in), func(Item) error { return nil }); err == nil {
				t.Error("no error")
			}
		})
	}
	_, err := Read(strings.NewReader(`<?xml version="1.0"?><rss><channel><title>News</title></channel></rss>`), func(Item) error { return nil })
	if !errors.Is(err, ErrNotWXR) {
		t.Errorf("an RSS feed: %v", err)
	}
	_, err = Read(strings.NewReader(`<?xml version="1.0" encoding="windows-1251"?><rss><channel></channel></rss>`), func(Item) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "windows-1251") {
		t.Errorf("another encoding: %v", err)
	}
}

func TestCleanReaderReplacesBytesThatArentUTF8(t *testing.T) {
	in := "<?xml version=\"1.0\"?><rss xmlns:wp=\"http://wordpress.org/export/1.2/\"><channel><wp:wxr_version>1.2</wp:wxr_version>" +
		"<item><title>Caf\xe9</title><wp:post_id>1</wp:post_id></item></channel></rss>"
	var got string
	if _, err := Read(strings.NewReader(in), func(it Item) error { got = it.Title; return nil }); err != nil {
		t.Fatal(err)
	}
	if got != "Caf�" {
		t.Errorf("title %q", got)
	}
}
