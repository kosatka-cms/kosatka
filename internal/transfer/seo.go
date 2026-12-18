package transfer

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// SEOTemplate - the templates of the pages' titles, descriptions, pictures
// and schema.org markup (entity.SEOTemplate): of all the content or of a
// ContentType's, of all the terms' pages or of a Vocabulary's, of the
// front page.
type SEOTemplate struct {
	// Pages - pagesOfContent, pagesOfTerms, pagesOfFront.
	Pages       string            `yaml:"pages"`
	ContentType string            `yaml:"content_type,omitempty"`
	Vocabulary  string            `yaml:"vocabulary,omitempty"`
	Title       string            `yaml:"title,omitempty"`
	Description string            `yaml:"description,omitempty"`
	Image       string            `yaml:"image,omitempty"`
	SchemaType  string            `yaml:"schema_type,omitempty"`
	SchemaProps map[string]string `yaml:"schema_props,omitempty"`
}

// What pages a template is of (SEOTemplate.Pages).
const (
	pagesOfContent = "content"
	pagesOfTerms   = "terms"
	pagesOfFront   = "front"
)

// name - the template's name among the entries: the pages it is of.
func (t *SEOTemplate) name() string {
	if of := t.ContentType + t.Vocabulary; of != "" {
		return t.Pages + ": " + of
	}
	return t.Pages
}

// empty - the template says nothing: the pages have the next one's.
func (t *SEOTemplate) empty() bool {
	return t.Title+t.Description+t.Image+t.SchemaType == "" && len(t.SchemaProps) == 0
}

// normalize - File.normalize of the template, as service.SEOService saves
// it.
func (t *SEOTemplate) normalize() {
	trim(&t.Pages, &t.ContentType, &t.Vocabulary, &t.Title, &t.Description, &t.Image, &t.SchemaType)
	for name, tpl := range t.SchemaProps {
		if tpl = strings.TrimSpace(tpl); tpl == "" {
			delete(t.SchemaProps, name)
		} else {
			t.SchemaProps[name] = tpl
		}
	}
	if len(t.SchemaProps) == 0 {
		t.SchemaProps = nil
	}
}

// readSEOTemplates reads the templates; one of a type or a vocabulary that
// is gone is of nothing.
func (s *Site) readSEOTemplates(ctx context.Context, h *snapshot) error {
	templates, err := s.seo.Templates(ctx)
	if err != nil {
		return err
	}
	for _, scope := range sortedKeys(templates) {
		d := templates[scope]
		t := SEOTemplate{
			Pages: pagesOfContent, Title: d.TitleTemplate, Description: d.DescriptionTemplate, Image: d.ImageTemplate,
			SchemaType: d.SchemaType, SchemaProps: d.SchemaProps,
		}
		switch typ, ofType := strings.CutPrefix(scope, entity.SEOTemplateTypeScope("")); {
		case scope == entity.SEOTemplateDefaultScope:
		case scope == entity.SEOTemplateTermScope:
			t.Pages = pagesOfTerms
		case scope == entity.SEOTemplateFrontScope:
			t.Pages = pagesOfFront
		case ofType:
			if _, ok := h.types[typ]; !ok {
				continue
			}
			t.ContentType = typ
		default:
			vid, ok := strings.CutPrefix(scope, entity.SEOTemplateTermScope+"__")
			id, _ := strconv.Atoi(vid)
			name, known := h.vocabularyName(id)
			if !ok || !known {
				continue
			}
			t.Pages, t.Vocabulary = pagesOfTerms, name
		}
		h.leaveFiles(SectionSEO, t.name(), t.Image)
		h.file.SEOTemplates = append(h.file.SEOTemplates, t)
	}
	slices.SortFunc(h.file.SEOTemplates, func(a, b SEOTemplate) int { return strings.Compare(a.name(), b.name()) })
	return nil
}

// dropEmptyTemplates takes the templates that say nothing out of both files
// when the other has none of the same pages: an empty one is the same as
// none.
func dropEmptyTemplates(a, b *File) {
	names := func(f *File) map[string]bool {
		out := map[string]bool{}
		for i := range f.SEOTemplates {
			out[f.SEOTemplates[i].name()] = true
		}
		return out
	}
	inA, inB := names(a), names(b)
	a.SEOTemplates = slices.DeleteFunc(a.SEOTemplates, func(t SEOTemplate) bool { return t.empty() && !inB[t.name()] })
	b.SEOTemplates = slices.DeleteFunc(b.SEOTemplates, func(t SEOTemplate) bool { return t.empty() && !inA[t.name()] })
}

func (c *comparison) checkSEOTemplate(p *Messages, v *SEOTemplate) {
	switch v.Pages {
	case pagesOfContent:
		if v.Vocabulary != "" {
			p.add(i18n.Errorf("a vocabulary's pages are its terms'"))
		}
		if v.ContentType != "" && !c.hasPages(v.ContentType) {
			p.add(i18n.Errorf("no content type \"@name\"", "@name", v.ContentType))
		}
	case pagesOfTerms:
		if v.ContentType != "" {
			p.add(i18n.Errorf("a content type's pages are its content's"))
		}
		if v.Vocabulary != "" && !c.available(KindVocabulary, v.Vocabulary) {
			p.add(i18n.Errorf("no vocabulary \"@name\"", "@name", v.Vocabulary))
		}
		if v.SchemaType != "" || len(v.SchemaProps) > 0 {
			p.add(i18n.Errorf("the terms' pages have no schema.org type"))
		}
		return
	case pagesOfFront:
		if v.ContentType != "" || v.Vocabulary != "" {
			p.add(i18n.Errorf("the front page is of no content type or vocabulary"))
		}
		if v.SchemaType != "" || len(v.SchemaProps) > 0 {
			p.add(i18n.Errorf("the front page has no schema.org type here: the site's markup is in Site information"))
		}
		return
	default:
		p.add(i18n.Errorf("pages \"@value\": @one, @two or @three", "@value", v.Pages, "@one", pagesOfContent, "@two", pagesOfTerms, "@three", pagesOfFront))
		return
	}
	if v.SchemaType == entity.SchemaNone && v.ContentType != "" {
		return
	}
	def, ok := entity.SchemaTypeByName(v.SchemaType)
	if !ok && v.SchemaType != "" {
		p.add(i18n.Errorf("schema_type \"@value\": unknown", "@value", v.SchemaType))
		return
	}
	for _, name := range sortedKeys(v.SchemaProps) {
		if !slices.ContainsFunc(def.Props, func(d entity.SchemaPropDef) bool { return d.Name == name }) {
			p.add(i18n.Errorf("schema_props: \"@name\" is none of its schema type's", "@name", name))
		}
	}
}

// fieldToken - a token of a field's value in a template.
var fieldToken = regexp.MustCompile(`(?:node|term):field:([a-z0-9_]+)`)

// tokenWarnings - the fields the templates name that aren't here.
func (c *comparison) tokenWarnings(templates ...string) Messages {
	var out Messages
	for _, m := range fieldToken.FindAllStringSubmatch(strings.Join(templates, "\n"), -1) {
		if _, ok := c.availableField(m[1]); !ok {
			out.add(i18n.Errorf("no field \"@name\" here: its token is empty", "@name", m[1]))
		}
	}
	return out
}

func (c *comparison) templateWarnings(v *SEOTemplate) Messages {
	all := []string{v.Title, v.Description, v.Image}
	for _, name := range sortedKeys(v.SchemaProps) {
		all = append(all, v.SchemaProps[name])
	}
	return c.tokenWarnings(all...)
}

func (w *writer) saveSEOTemplate(ctx context.Context, e entry) error {
	v := e.value.(*SEOTemplate)
	scope := entity.SEOTemplateDefaultScope
	switch {
	case v.ContentType != "":
		scope = entity.SEOTemplateTypeScope(v.ContentType)
	case v.Vocabulary != "":
		scope = entity.SEOTemplateVocabularyScope(w.here.vocabularies[v.Vocabulary].ID)
	case v.Pages == pagesOfTerms:
		scope = entity.SEOTemplateTermScope
	case v.Pages == pagesOfFront:
		scope = entity.SEOTemplateFrontScope
	}
	return w.site.seo.SaveTemplate(ctx, entity.SEOTemplate{
		Scope: scope, TitleTemplate: v.Title, DescriptionTemplate: v.Description, ImageTemplate: v.Image,
		SchemaType: v.SchemaType, SchemaProps: v.SchemaProps,
	})
}
