// `keel plugin ...`: the local plugin package surfaces — the official catalog,
// package validation, and the catalog generation gate. It is the authoring
// half of the plugin standard, not a second lifecycle API: installing,
// enabling and uninstalling remain POST /v1/plugins/* through the manager.
//
// Source of truth:
//
//	plugins/<id>/plugin.yaml          the official packages (generated catalog)
//	plugins/catalog.json              the checked-in index this command gates
//	internal/plugincatalog            the generator/validator
//	docs/PLUGIN-AUTHORING.md          the authoring standard
//	docs/COMMUNITY-PLUGINS.md         the community listing and review policy
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/jixoai/keel/internal/hookset"
	"github.com/jixoai/keel/internal/plugincatalog"
	"github.com/jixoai/keel/internal/pluginpkg"
	"github.com/jixoai/keel/plugins"
)

func runPluginCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		pluginUsage(stderr)
		return 2
	}
	switch args[0] {
	case "list":
		return runPluginList(args[1:], stdout, stderr)
	case "validate":
		return runPluginValidate(args[1:], stdout, stderr)
	case "catalog":
		return runPluginCatalog(args[1:], stdout, stderr)
	case "help", "--help", "-h":
		pluginUsage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "keel plugin: unknown command %q\n\n", args[0])
		pluginUsage(stderr)
		return 2
	}
}

func pluginUsage(w io.Writer) {
	fmt.Fprint(w, `keel plugin — the official plugin catalog and the package authoring gate

Usage:
  keel plugin list [--json] [--community|--all]
      List the official plugin catalog embedded in this binary. Community
      listings are separate, say "not endorsed", and are shown only when
      asked for (or with --all). --json prints the whole catalog document.

  keel plugin validate <dir>... [--official] [--json] [--keel-version <v>]
      Validate plugin packages with the same parser, manifest rules and
      engines.keel gate the install path runs. --official additionally
      requires a display name and the EXTENSIBILITY.md/extensibility.json
      documents (the official release gate).

  keel plugin catalog --check [--plugins <dir>] [--path <file>] [--keel-version <v>]
  keel plugin catalog --write --source-ref <tag|commit> [--plugins <dir>] [--path <file>] [--keel-version <v>]
      Verify (--check) or regenerate (--write) plugins/catalog.json from the
      package manifests. --write requires the explicit ref whose package trees
      were hashed (normally the output of git rev-parse HEAD after committing
      the package
      changes); it is never derived from the host version. --check reads the ref
      recorded in the catalog and rebuilds against the current tree.

The authoring standard is docs/PLUGIN-AUTHORING.md; the community listing
policy is docs/COMMUNITY-PLUGINS.md.
`)
}

// --- list -------------------------------------------------------------------

func runPluginList(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("keel plugin list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		asJSON    = fs.Bool("json", false, "print the catalog document")
		community = fs.Bool("community", false, "list community entries only")
		all       = fs.Bool("all", false, "list official and community entries")
	)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "keel plugin list: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	if *community && *all {
		fmt.Fprintln(stderr, "keel plugin list: --community and --all are mutually exclusive")
		return 2
	}
	catalog, err := plugins.Catalog()
	if err != nil {
		fmt.Fprintf(stderr, "keel plugin list: %v\n", err)
		return 1
	}
	if problems := plugincatalog.Validate(catalog, version); len(problems) > 0 {
		for _, problem := range problems {
			fmt.Fprintf(stderr, "keel plugin list: invalid embedded catalog: %s\n", problem.String())
		}
		return 1
	}
	if *asJSON {
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(catalog); err != nil {
			fmt.Fprintf(stderr, "keel plugin list: %v\n", err)
			return 1
		}
		return 0
	}
	showOfficial := !*community
	showCommunity := *community || *all
	if showOfficial {
		writeOfficialTable(stdout, catalog.Official)
	}
	if showCommunity {
		if showOfficial {
			fmt.Fprintln(stdout)
		}
		writeCommunityTable(stdout, catalog.Community)
	}
	return 0
}

func writeOfficialTable(w io.Writer, entries []plugincatalog.OfficialEntry) {
	fmt.Fprintf(w, "Official plugins (%d)\n", len(entries))
	if len(entries) == 0 {
		fmt.Fprintln(w, "  (none)")
		return
	}
	table := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(table, "ID\tVERSION\tSTATUS\tKIND\tTOOLS\tNAME")
	for _, entry := range entries {
		status := string(entry.Status)
		if entry.Status == pluginpkg.AvailabilityDeferred {
			status = "deferred"
		}
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%d\t%s\n",
			entry.ID, entry.Version, status, entry.Kind, len(entry.Capabilities.Tools), entry.Name)
	}
	table.Flush()
	for _, entry := range entries {
		if entry.Status == pluginpkg.AvailabilityDeferred {
			fmt.Fprintf(w, "\n%s is deferred: %s\n", entry.ID, entry.StatusNote)
		}
	}
}

func writeCommunityTable(w io.Writer, entries []plugincatalog.CommunityEntry) {
	fmt.Fprintf(w, "Community listings (%d) — listed, not endorsed, not supported by Keel\n", len(entries))
	if len(entries) == 0 {
		fmt.Fprintln(w, "  (none)")
		return
	}
	table := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(table, "ID\tVERSION\tSTATUS\tSOURCE\tNAME")
	for _, entry := range entries {
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\n", entry.ID, entry.Version, entry.Status, entry.Source.Repo, entry.Name)
	}
	table.Flush()
}

// --- validate ---------------------------------------------------------------

type pluginValidation struct {
	Path    string                 `json:"path"`
	ID      string                 `json:"id,omitempty"`
	Version string                 `json:"version,omitempty"`
	Hash    string                 `json:"hash,omitempty"`
	Tools   []string               `json:"tools,omitempty"`
	OK      bool                   `json:"ok"`
	Fields  []pluginpkg.FieldError `json:"fields,omitempty"`
	Error   string                 `json:"error,omitempty"`
}

func runPluginValidate(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("keel plugin validate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		asJSON      = fs.Bool("json", false, "print machine-readable results")
		official    = fs.Bool("official", false, "apply the official package gate (name + extensibility documents)")
		keelVersion = fs.String("keel-version", version, "host version used by the engines.keel gate")
	)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() == 0 {
		fmt.Fprintln(stderr, "keel plugin validate: name at least one package directory")
		return 2
	}
	env := pluginpkg.Environment{
		KeelVersion:          *keelVersion,
		KnownHookEvent:       hookset.Valid,
		RequireExtensibility: *official,
		RequireName:          *official,
	}
	results := make([]pluginValidation, 0, fs.NArg())
	failures := 0
	for _, path := range fs.Args() {
		result := pluginValidation{Path: path}
		pkg := pluginpkg.LoadDir(path, env)
		switch {
		case !pkg.Usable():
			result.Error = problemText(pkg.Problem)
			result.Fields = problemFields(pkg.Problem)
		default:
			if err := pkg.Manifest.CheckEngines(*keelVersion); err != nil {
				result.ID = pkg.Manifest.ID
				result.Version = pkg.Manifest.Version
				result.Fields = pluginpkg.FieldErrors(err)
				result.Error = err.Error()
				break
			}
			result.ID = pkg.Manifest.ID
			result.Version = pkg.Manifest.Version
			result.Hash = pkg.Hash
			for _, tool := range pkg.Manifest.PublishedTools() {
				result.Tools = append(result.Tools, tool.Published)
			}
			result.OK = true
		}
		if !result.OK {
			failures++
		}
		results = append(results, result)
	}
	if *asJSON {
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(map[string]any{"packages": results}); err != nil {
			fmt.Fprintf(stderr, "keel plugin validate: %v\n", err)
			return 1
		}
	} else {
		for _, result := range results {
			if result.OK {
				fmt.Fprintf(stdout, "OK   %s  %s %s  sha256:%s  tools=%s\n",
					result.Path, result.ID, result.Version, shortDigest(result.Hash), strings.Join(result.Tools, ","))
				continue
			}
			fmt.Fprintf(stdout, "FAIL %s  %s\n", result.Path, result.Error)
			for _, field := range result.Fields {
				fmt.Fprintf(stdout, "       %s\n", field.String())
			}
		}
		fmt.Fprintf(stdout, "\n%d package(s) checked, %d failure(s)\n", len(results), failures)
	}
	if failures > 0 {
		return 1
	}
	return 0
}

func problemText(problem *pluginpkg.Problem) string {
	if problem == nil {
		return "package is not usable"
	}
	return problem.Reason
}

func problemFields(problem *pluginpkg.Problem) []pluginpkg.FieldError {
	if problem == nil {
		return nil
	}
	return problem.Fields
}

func shortDigest(digest string) string {
	if len(digest) <= 12 {
		return digest
	}
	return digest[:12]
}

// --- catalog ----------------------------------------------------------------

func runPluginCatalog(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("keel plugin catalog", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		check       = fs.Bool("check", false, "verify the checked-in catalog matches the packages")
		write       = fs.Bool("write", false, "regenerate the catalog from the packages")
		pluginsRoot = fs.String("plugins", "plugins", "filesystem root whose subdirectories are official packages (source paths stay plugins/<id>)")
		catalogPath = fs.String("path", filepath.Join("plugins", "catalog.json"), "catalog file")
		keelVersion = fs.String("keel-version", version, "host version used by the engines.keel gate")
		sourceRef   = fs.String("source-ref", "", "with --write: commit/tag whose package trees were hashed; not derived from the host version")
	)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "keel plugin catalog: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	if *check == *write {
		fmt.Fprintln(stderr, "keel plugin catalog: choose exactly one of --check or --write")
		return 2
	}
	if *check {
		if strings.TrimSpace(*sourceRef) != "" {
			fmt.Fprintln(stderr, "keel plugin catalog: --source-ref is only valid with --write; --check reads the ref recorded in the catalog")
			return 2
		}
		problems, err := plugincatalog.Check(*pluginsRoot, *catalogPath, *keelVersion)
		if err != nil {
			fmt.Fprintf(stderr, "keel plugin catalog: %v\n", err)
			return 1
		}
		if len(problems) > 0 {
			for _, problem := range problems {
				fmt.Fprintf(stderr, "FAIL %s\n", problem.String())
			}
			fmt.Fprintf(stderr, "\n%d catalog problem(s); run `keel plugin catalog --write` after changing a package or the community list\n", len(problems))
			return 1
		}
		catalog, err := plugincatalog.ReadFile(*catalogPath, *keelVersion)
		if err != nil {
			fmt.Fprintf(stderr, "keel plugin catalog: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "OK   %s  %d official, %d community\n", *catalogPath, len(catalog.Official), len(catalog.Community))
		return 0
	}
	if strings.TrimSpace(*sourceRef) == "" {
		fmt.Fprintln(stderr, "keel plugin catalog: --write requires --source-ref <tag|commit> whose package trees were hashed")
		fmt.Fprintln(stderr, "commit the package changes first, then run: keel plugin catalog --write --source-ref $(git rev-parse HEAD)")
		return 2
	}
	community := []plugincatalog.CommunityEntry{}
	if raw, err := os.ReadFile(*catalogPath); err == nil {
		existing, err := plugincatalog.Parse(raw)
		if err != nil {
			fmt.Fprintf(stderr, "keel plugin catalog: %v\n", err)
			return 1
		}
		community = existing.Community
	} else if !os.IsNotExist(err) {
		fmt.Fprintf(stderr, "keel plugin catalog: %v\n", err)
		return 1
	}
	catalog, err := plugincatalog.Build(*pluginsRoot, *keelVersion, *sourceRef, community)
	if err != nil {
		fmt.Fprintf(stderr, "keel plugin catalog: %v\n", err)
		return 1
	}
	if err := plugincatalog.WriteFile(*catalogPath, catalog); err != nil {
		fmt.Fprintf(stderr, "keel plugin catalog: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "wrote %s  %d official, %d community\n", *catalogPath, len(catalog.Official), len(catalog.Community))
	return 0
}
