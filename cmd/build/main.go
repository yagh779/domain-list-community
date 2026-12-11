// Command build assembles the minimal dlc.dat for sing-geosite.
//
// It builds the data directly from the upstream v2fly/domain-list-community
// source tree (the `data/` directory) using the ported parser in internal/dlc,
// so this fork no longer depends on a pre-built dlc.dat from any source.
//
// Two lists are resolved, each feeding one sing-geosite tag:
//
//   - "geolocation-!cn": resolved normally, keeping only domains tagged @cn
//     (=> tag geolocation-!cn@cn)
//   - "cn":              resolved with inclusion bans ignored, keeping only
//     domains tagged @!cn (=> tag cn@!cn)
//
// Every other domain is dropped, so the published dlc.dat stays tiny while the
// two tags sing-geosite builds are byte-for-byte identical.
package main

import (
	"fmt"
	"os"
	"slices"

	"github.com/v2fly/domain-list-community/internal/dlc"
	router "github.com/v2fly/v2ray-core/v5/app/router/routercommon"
	"google.golang.org/protobuf/proto"
)

// toGeoSite converts entries carrying attr into a router.GeoSite, preserving
// every domain attribute so the downstream tag selection is unchanged.
func toGeoSite(countryCode string, entries []*dlc.Entry, attr string) *router.GeoSite {
	site := &router.GeoSite{
		CountryCode: countryCode,
		Domain:      make([]*router.Domain, 0, len(entries)),
	}
	for _, entry := range entries {
		if !slices.Contains(entry.Attrs, attr) {
			continue
		}
		pdomain := &router.Domain{Value: entry.Value}
		for _, a := range entry.Attrs {
			pdomain.Attribute = append(pdomain.Attribute, &router.Domain_Attribute{
				Key:        a,
				TypedValue: &router.Domain_Attribute_BoolValue{BoolValue: true},
			})
		}
		switch entry.Type {
		case dlc.RuleTypeDomain:
			pdomain.Type = router.Domain_RootDomain
		case dlc.RuleTypeRegexp:
			pdomain.Type = router.Domain_Regex
		case dlc.RuleTypeKeyword:
			pdomain.Type = router.Domain_Plain
		case dlc.RuleTypeFullDomain:
			pdomain.Type = router.Domain_Full
		}
		site.Domain = append(site.Domain, pdomain)
	}
	return site
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "build:", err)
	os.Exit(1)
}

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: build <v2fly-data-dir> <out-dlc.dat>")
		os.Exit(2)
	}
	dataDir := os.Args[1]
	outPath := os.Args[2]

	// geolocation-!cn@cn: resolve normally so upstream `@-attr` bans apply.
	geoProc := dlc.NewProcessor(false)
	if err := geoProc.LoadDir(dataDir); err != nil {
		fatal(err)
	}
	geoList, err := geoProc.ResolveList("GEOLOCATION-!CN")
	if err != nil {
		fatal(err)
	}

	// cn@!cn: resolve with inclusion bans ignored so every @!cn-tagged domain in
	// the cn closure is kept, including the overseas-only services upstream
	// excludes from geolocation-cn via `@-!cn`.
	cnProc := dlc.NewProcessor(true)
	if err := cnProc.LoadDir(dataDir); err != nil {
		fatal(err)
	}
	cnList, err := cnProc.ResolveList("CN")
	if err != nil {
		fatal(err)
	}

	cnSite := toGeoSite("cn", cnList.FinalEntries, "!cn")
	geoSite := toGeoSite("geolocation-!cn", geoList.FinalEntries, "cn")

	out := &router.GeoSiteList{
		Entry: []*router.GeoSite{cnSite, geoSite},
	}
	b, err := proto.Marshal(out)
	if err != nil {
		fatal(err)
	}
	if err := os.WriteFile(outPath, b, 0o644); err != nil {
		fatal(err)
	}
	fmt.Fprintf(os.Stderr, "wrote %s: cn(!cn)=%d domains, geolocation-!cn(cn)=%d domains\n",
		outPath, len(cnSite.Domain), len(geoSite.Domain))
}
