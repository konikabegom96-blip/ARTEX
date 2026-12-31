package pocpack

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	MaxCustomTitleRunes    = 200
	MaxCustomCategoryRunes = 64
	MaxCustomTags          = 20
	MaxCustomTagRunes      = 40
	MaxCustomSummaryRunes  = 400
	MaxCustomSourceRunes   = 500
	MaxCustomContentRunes  = 120000
)

// ErrPocEntryInvalid is wrapped by every validation error from
// NormalizeCustomEntry, so handlers can map it to HTTP 400.
var ErrPocEntryInvalid = errors.New("invalid POC entry")

var customCategoryRE = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// CustomEntryInput is the operator-authored form of a POC methodology entry.
type CustomEntryInput struct {
	Title    string   `json:"title"`
	Category string   `json:"category"`
	Tags     []string `json:"tags"`
	Summary  string   `json:"summary"`
	Content  string   `json:"content"`
	Source   string   `json:"source"`
}

func hasControlRune(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool {
		return unicode.IsControl(r) && r != '\n' && r != '\t'
	})
}

// NormalizeCustomEntry validates and canonicalizes an operator-authored entry.
// The returned value is safe to store and to pass to the same ranking/search
// code that serves the embedded pack.
func NormalizeCustomEntry(in CustomEntryInput) (CustomEntryInput, error) {
	title := strings.Join(strings.Fields(in.Title), " ")
	if title == "" {
		return in, fmt.Errorf("%w: title is required", ErrPocEntryInvalid)
	}
	if utf8.RuneCountInString(title) > MaxCustomTitleRunes {
		return in, fmt.Errorf("%w: title must be at most %d characters", ErrPocEntryInvalid, MaxCustomTitleRunes)
	}

	category := strings.ToLower(strings.TrimSpace(in.Category))
	if category == "" {
		return in, fmt.Errorf("%w: category is required", ErrPocEntryInvalid)
	}
	if !customCategoryRE.MatchString(category) || utf8.RuneCountInString(category) > MaxCustomCategoryRunes {
		return in, fmt.Errorf("%w: category must be a lowercase slug (letters, digits, hyphen or underscore, at most %d characters)", ErrPocEntryInvalid, MaxCustomCategoryRunes)
	}

	content := strings.TrimSpace(in.Content)
	if content == "" {
		return in, fmt.Errorf("%w: content is required", ErrPocEntryInvalid)
	}
	if utf8.RuneCountInString(content) > MaxCustomContentRunes {
		return in, fmt.Errorf("%w: content must be at most %d characters", ErrPocEntryInvalid, MaxCustomContentRunes)
	}

	seen := map[string]bool{}
	tags := make([]string, 0, len(in.Tags))
	for _, raw := range in.Tags {
		for _, part := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == '，' }) {
			tag := strings.ToLower(strings.Join(strings.Fields(part), " "))
			if tag == "" {
				continue
			}
			if hasControlRune(tag) {
				return in, fmt.Errorf("%w: tags must not contain control characters", ErrPocEntryInvalid)
			}
			if utf8.RuneCountInString(tag) > MaxCustomTagRunes {
				return in, fmt.Errorf("%w: each tag must be at most %d characters", ErrPocEntryInvalid, MaxCustomTagRunes)
			}
			if !seen[tag] {
				seen[tag] = true
				tags = append(tags, tag)
			}
		}
	}
	if len(tags) > MaxCustomTags {
		return in, fmt.Errorf("%w: at most %d tags are allowed", ErrPocEntryInvalid, MaxCustomTags)
	}

	summary := strings.Join(strings.Fields(in.Summary), " ")
	if summary == "" {
		summary = strings.Join(strings.Fields(content), " ")
	}
	if utf8.RuneCountInString(summary) > MaxCustomSummaryRunes {
		summary = string([]rune(summary)[:MaxCustomSummaryRunes-1]) + "…"
	}
	if hasControlRune(summary) {
		return in, fmt.Errorf("%w: summary must not contain control characters", ErrPocEntryInvalid)
	}

	source := strings.Join(strings.Fields(in.Source), " ")
	if source == "" {
		source = "manual"
	}
	if hasControlRune(source) {
		return in, fmt.Errorf("%w: source must not contain control characters", ErrPocEntryInvalid)
	}
	if utf8.RuneCountInString(source) > MaxCustomSourceRunes {
		return in, fmt.Errorf("%w: source must be at most %d characters", ErrPocEntryInvalid, MaxCustomSourceRunes)
	}

	return CustomEntryInput{
		Title:    title,
		Category: category,
		Tags:     tags,
		Summary:  summary,
		Content:  content,
		Source:   source,
	}, nil
}
