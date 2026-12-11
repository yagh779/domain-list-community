// Package dlc implements the v2fly domain-list parser and inclusion resolver.
//
// It is a self-contained port of the parsing and resolution logic of
// v2fly/domain-list-community. Keeping it in-repo lets this fork rebuild its
// trimmed dlc.dat directly from the upstream data/ source tree instead of
// depending on a pre-built dlc.dat.
//
// The only behavioural addition is Processor.IgnoreBanAttrs: when set, an
// inclusion's `@-attr` ban filters are ignored during resolution. This is used
// to collect every domain tagged @!cn in the cn closure, regardless of the
// `include:... @-!cn` exclusions that upstream uses to drop overseas-only
// services from geolocation-cn.
package dlc

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Rule type names as they appear in the v2fly data files.
const (
	RuleTypeDomain     string = "domain"
	RuleTypeFullDomain string = "full"
	RuleTypeKeyword    string = "keyword"
	RuleTypeRegexp     string = "regexp"
	RuleTypeInclude    string = "include"
)

// SupportedRuleTypes lists the accepted rule type prefixes.
var SupportedRuleTypes = map[string]bool{
	RuleTypeDomain:     true,
	RuleTypeFullDomain: true,
	RuleTypeKeyword:    true,
	RuleTypeRegexp:     true,
	RuleTypeInclude:    true,
}

const (
	maxDomainLen int = 253 // Maximum length of a domain name
	maxLabelLen  int = 63  // Maximum length of a single label
)

// Entry is a single parsed rule.
type Entry struct {
	Type  string
	Value string
	Attrs []string
	Plain string
}

// Inclusion is a parsed `include:` directive.
type Inclusion struct {
	Source    string
	MustAttrs []string
	BanAttrs  []string
}

// ParsedList holds one list's direct entries and inclusions together with the
// resolution state filled in by ResolveList.
type ParsedList struct {
	Inclusions []*Inclusion
	Entries    []*Entry // Entries parsed from the list itself

	Resolving    bool
	Resolved     bool
	RoughEntries map[string]*Entry // Deduplicated direct and included entries
	FinalEntries []*Entry          // Sorted entries without redundant subdomains
}

// Processor parses data files and resolves list inclusions.
type Processor struct {
	parsedListByName map[string]*ParsedList

	// IgnoreBanAttrs disables `@-attr` inclusion bans when true.
	IgnoreBanAttrs bool
}

// NewProcessor returns a Processor. When ignoreBanAttrs is true, inclusion ban
// filters are ignored during ResolveList.
func NewProcessor(ignoreBanAttrs bool) *Processor {
	return &Processor{
		parsedListByName: make(map[string]*ParsedList),
		IgnoreBanAttrs:   ignoreBanAttrs,
	}
}

func (p *Processor) getOrCreateParsedList(name string) *ParsedList {
	pl, exist := p.parsedListByName[name]
	if !exist {
		pl = new(ParsedList)
		p.parsedListByName[name] = pl
	}
	return pl
}

// LoadDir walks a data directory and parses every regular file as a list named
// after its base name (upper-cased).
func (p *Processor) LoadDir(path string) error {
	return filepath.WalkDir(path, func(filePath string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		listName := strings.ToUpper(filepath.Base(filePath))
		if !validateSiteName(listName) {
			return fmt.Errorf("invalid list name %q (file %q)", listName, filePath)
		}
		return p.loadData(listName, filePath)
	})
}

func (p *Processor) loadData(listName string, path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()

	pl := p.getOrCreateParsedList(listName)
	scanner := bufio.NewScanner(file)
	lineIdx := 0
	for scanner.Scan() {
		lineIdx++
		line, _, _ := strings.Cut(scanner.Text(), "#") // Remove comments
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		typ, rule, isTypeSpecified := strings.Cut(line, ":")
		if !isTypeSpecified { // Default rule type
			typ, rule = RuleTypeDomain, typ
		} else {
			typ = strings.ToLower(typ)
		}
		if !SupportedRuleTypes[typ] {
			return fmt.Errorf("unsupported rule type %q in %q at line %d", typ, path, lineIdx)
		}

		if typ == RuleTypeInclude {
			inc, err := parseInclusion(rule)
			if err != nil {
				return fmt.Errorf("error in %q at line %d: %w", path, lineIdx, err)
			}
			pl.Inclusions = append(pl.Inclusions, inc)
		} else {
			entry, affs, err := parseEntry(typ, rule)
			if err != nil {
				return fmt.Errorf("error in %q at line %d: %w", path, lineIdx, err)
			}
			for _, aff := range affs {
				apl := p.getOrCreateParsedList(aff)
				apl.Entries = append(apl.Entries, entry)
			}
			pl.Entries = append(pl.Entries, entry)
		}
	}

	if err := scanner.Err(); err != nil {
		return fmt.Errorf("error in %q at line %d: %w", path, lineIdx+1, err)
	}
	return nil
}

func parseEntry(typ, rule string) (*Entry, []string, error) {
	entry := &Entry{Type: typ}
	parts := strings.Fields(rule)
	if len(parts) == 0 {
		return entry, nil, fmt.Errorf("empty domain rule")
	}
	// Parse value
	switch entry.Type {
	case RuleTypeRegexp:
		if _, err := regexp.Compile(parts[0]); err != nil {
			return entry, nil, fmt.Errorf("invalid regexp %q: %w", parts[0], err)
		}
		entry.Value = parts[0]
	case RuleTypeDomain, RuleTypeFullDomain:
		entry.Value = strings.ToLower(parts[0])
		if !validateDomainName(entry.Value) {
			return entry, nil, fmt.Errorf("invalid domain: %q", entry.Value)
		}
	case RuleTypeKeyword:
		entry.Value = strings.ToLower(parts[0])
		if !validateDomainChars(entry.Value) {
			return entry, nil, fmt.Errorf("invalid keyword: %q", entry.Value)
		}
	default:
		return entry, nil, fmt.Errorf("unknown rule type: %q", entry.Type)
	}
	plen := len(entry.Type) + len(entry.Value) + 1

	// Parse attributes and affiliations
	var affs []string
	for _, part := range parts[1:] {
		switch part[0] {
		case '@':
			attr := strings.ToLower(part[1:])
			if !validateAttrChars(attr) {
				return entry, affs, fmt.Errorf("invalid attribute: %q", attr)
			}
			entry.Attrs = append(entry.Attrs, attr)
			plen += 2 + len(attr)
		case '&':
			aff := strings.ToUpper(part[1:])
			if !validateSiteName(aff) {
				return entry, affs, fmt.Errorf("invalid affiliation: %q", aff)
			}
			affs = append(affs, aff)
		default:
			return entry, affs, fmt.Errorf("unknown field: %q", part)
		}
	}

	slices.Sort(entry.Attrs)                  // Sort attributes
	entry.Attrs = slices.Compact(entry.Attrs) // Remove duplicated attributes
	// Formatted plain entry: type:domain.tld:@attr1,@attr2
	var plain strings.Builder
	plain.Grow(plen)
	plain.WriteString(entry.Type)
	plain.WriteByte(':')
	plain.WriteString(entry.Value)
	for i, attr := range entry.Attrs {
		if i == 0 {
			plain.WriteByte(':')
		} else {
			plain.WriteByte(',')
		}
		plain.WriteByte('@')
		plain.WriteString(attr)
	}
	entry.Plain = plain.String()
	return entry, affs, nil
}

func parseInclusion(rule string) (*Inclusion, error) {
	parts := strings.Fields(rule)
	if len(parts) == 0 {
		return nil, fmt.Errorf("empty inclusion")
	}
	inc := &Inclusion{Source: strings.ToUpper(parts[0])}
	if !validateSiteName(inc.Source) {
		return inc, fmt.Errorf("invalid included list name: %q", inc.Source)
	}

	// Parse attributes
	for _, part := range parts[1:] {
		switch part[0] {
		case '@':
			attr := strings.ToLower(part[1:])
			if battr, ok := strings.CutPrefix(attr, "-"); ok {
				if !validateAttrChars(battr) {
					return inc, fmt.Errorf("invalid ban attribute: %q", battr)
				}
				inc.BanAttrs = append(inc.BanAttrs, battr)
			} else {
				if !validateAttrChars(attr) {
					return inc, fmt.Errorf("invalid must attribute: %q", attr)
				}
				inc.MustAttrs = append(inc.MustAttrs, attr)
			}
		case '&':
			return inc, fmt.Errorf("affiliation is not allowed for inclusion")
		default:
			return inc, fmt.Errorf("unknown field: %q", part)
		}
	}
	return inc, nil
}

func validateDomainChars(domain string) bool {
	if domain == "" {
		return false
	}
	for i := range domain {
		c := domain[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '.' || c == '-' {
			continue
		}
		return false
	}
	return true
}

// validateDomainName reports whether the domain is a valid domain name, so that
// typos like "example..com" or "-example.com" are not silently built into rules
// which can never match any domain.
func validateDomainName(domain string) bool {
	if !validateDomainChars(domain) || len(domain) > maxDomainLen {
		return false
	}
	for label := range strings.SplitSeq(domain, ".") {
		if label == "" || len(label) > maxLabelLen || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
	}
	return true
}

func validateAttrChars(attr string) bool {
	if attr == "" {
		return false
	}
	for i := range attr {
		c := attr[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '!' {
			continue
		}
		return false
	}
	return true
}

func validateSiteName(name string) bool {
	if name == "" {
		return false
	}
	for i := range name {
		c := name[i]
		if (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '!' || c == '-' {
			continue
		}
		return false
	}
	return true
}

func (p *Processor) isMatchAttrFilters(entry *Entry, incFilter *Inclusion) bool {
	if len(entry.Attrs) == 0 {
		return len(incFilter.MustAttrs) == 0
	}
	for _, m := range incFilter.MustAttrs {
		if !slices.Contains(entry.Attrs, m) {
			return false
		}
	}
	if !p.IgnoreBanAttrs {
		for _, b := range incFilter.BanAttrs {
			if slices.Contains(entry.Attrs, b) {
				return false
			}
		}
	}
	return true
}

// polishList trims redundant full/domain type subdomains and returns a sorted
// list. A domain with attr(s) trims subdomains with the same attr(s) and
// subdomains without attr; a subdomain with attr(s) can only be trimmed by a
// parent domain with the same attr(s).
func polishList(roughMap map[string]*Entry) []*Entry {
	finalList := make([]*Entry, 0, len(roughMap))
	queuingList := make([]*Entry, 0, len(roughMap))
	parentsMap := make(map[string]bool)
	for _, entry := range roughMap {
		switch entry.Type { // Bypass regexp and keyword
		case RuleTypeRegexp, RuleTypeKeyword:
			finalList = append(finalList, entry)
		case RuleTypeDomain:
			parentsMap[entry.Value] = true
			if len(entry.Attrs) != 0 {
				// `sub.example.org:@attr1,@attr2`
				// Ensure no dot exists except the domain (entry.Value) part
				_, domainAndAttrs, _ := strings.Cut(entry.Plain, ":")
				parentsMap[domainAndAttrs] = true
			}
			queuingList = append(queuingList, entry)
		case RuleTypeFullDomain:
			queuingList = append(queuingList, entry)
		}
	}

	for _, qentry := range queuingList {
		isRedundant := false
		var pd string // To be parent domain (with attrs)
		if len(qentry.Attrs) == 0 {
			pd = qentry.Value
		} else {
			_, pd, _ = strings.Cut(qentry.Plain, ":")
		}
		if qentry.Type == RuleTypeFullDomain {
			pd = "." + pd // So that `domain:example.org` overrides `full:example.org`
		}
		for {
			var hasParent bool
			_, pd, hasParent = strings.Cut(pd, ".") // Go for next parent
			if !hasParent {
				break
			}
			if parentsMap[pd] {
				isRedundant = true
				break
			}
		}
		if !isRedundant {
			finalList = append(finalList, qentry)
		}
	}
	// Sort final entries
	slices.SortFunc(finalList, func(a, b *Entry) int {
		return strings.Compare(a.Plain, b.Plain)
	})
	return finalList
}

// ResolveList resolves the inclusions of the named list and returns it. The
// name is upper-cased before lookup.
func (p *Processor) ResolveList(plname string) (*ParsedList, error) {
	plname = strings.ToUpper(plname)
	pl, ok := p.parsedListByName[plname]
	if !ok {
		return nil, fmt.Errorf("list %q not found", plname)
	}
	if pl.Resolved {
		return pl, nil
	}
	if pl.Resolving {
		return nil, fmt.Errorf("circular inclusion in: %q", plname)
	}
	pl.Resolving = true
	defer func() { pl.Resolving = false }()

	roughEntries := make(map[string]*Entry) // Avoid basic duplicates
	for _, dentry := range pl.Entries {     // Add direct entries
		roughEntries[dentry.Plain] = dentry
	}
	for _, inc := range pl.Inclusions { // Add included entries
		ipl, err := p.ResolveList(inc.Source)
		if err != nil {
			return nil, fmt.Errorf("failed to resolve inclusion %q: %w", inc.Source, err)
		}
		isFullInc := len(inc.MustAttrs) == 0 && len(inc.BanAttrs) == 0
		// Filter the unpolished entries of the source list, otherwise a selective
		// inclusion would lose rules pruned in the source list as redundant
		// subdomains of a parent rule that is filtered out here.
		for _, ientry := range ipl.RoughEntries {
			if isFullInc || p.isMatchAttrFilters(ientry, inc) {
				roughEntries[ientry.Plain] = ientry
			}
		}
	}
	pl.RoughEntries = roughEntries
	if len(roughEntries) == 0 {
		fmt.Fprintf(os.Stderr, "[Warn] ignore empty list %q\n", plname)
	} else {
		pl.FinalEntries = polishList(roughEntries)
	}
	pl.Resolved = true
	return pl, nil
}
