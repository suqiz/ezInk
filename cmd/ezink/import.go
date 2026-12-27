package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"ezink/internal/config"
	"ezink/internal/importwp"
	"ezink/internal/publish"
	"ezink/internal/store"
)

func importWordPress(args []string) error {
	if len(args) < 2 || args[0] != "wordpress" {
		return fmt.Errorf("usage: ezink import wordpress export.xml [--uploads DIR] [--dry-run|--apply] [--instance DIR] [--report NEW_FILE]")
	}
	file := args[1]
	f := flags("import wordpress")
	dir := instanceFlag(f)
	uploads := f.String("uploads", "", "local copy of WordPress uploads")
	zone := f.String("timezone", "Asia/Shanghai", "source timezone for dates without GMT")
	apply := f.Bool("apply", false, "write drafts to the isolated instance")
	dry := f.Bool("dry-run", false, "inspect without writing")
	reportPath := f.String("report", "", "new private JSON report file")
	if e := f.Parse(args[2:]); e != nil {
		return e
	}
	if f.NArg() != 0 || (*apply && *dry) {
		return fmt.Errorf("invalid import options")
	}
	input, e := os.Open(file)
	if e != nil {
		return e
	}
	defer input.Close()
	var s *store.Store
	if *apply {
		abs, e := filepath.Abs(*dir)
		if e != nil {
			return e
		}
		if _, e = config.Load(abs); e != nil {
			return e
		}
		lock, e := publish.InstanceLock(abs)
		if e != nil {
			return e
		}
		defer lock.Close()
		s, e = store.Open(abs)
		if e != nil {
			return e
		}
		defer s.Close()
	} else if _, e := os.Stat(filepath.Join(*dir, "private", "ezink.db")); e == nil {
		s, e = store.OpenReadOnly(*dir)
		if e != nil {
			return e
		}
		defer s.Close()
	}
	report, e := importwp.Run(input, importwp.Options{Uploads: *uploads, Timezone: *zone, Apply: *apply, Store: s})
	if e != nil {
		return e
	}
	if *reportPath != "" {
		out, e := os.OpenFile(*reportPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return e
		}
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		e = enc.Encode(report)
		ce := out.Close()
		if e != nil {
			return e
		}
		if ce != nil {
			return ce
		}
	}
	counts := map[string]int{}
	for _, x := range report.Entries {
		counts[x.Status]++
	}
	fmt.Printf("Import applied=%t status=%v\n", report.Applied, counts)
	if counts["blocked"]+counts["conflict"] > 0 {
		return fmt.Errorf("import contains blocked or conflicting items; inspect the private report")
	}
	return nil
}
