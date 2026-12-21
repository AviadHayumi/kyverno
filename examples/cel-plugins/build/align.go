// SPDX-License-Identifier: Apache-2.0

// Command align prints an alternate provider go.mod with Kyverno's versions
// of shared modules. Run it from the Kyverno module root.
package main

import (
	"log"
	"os"
	"path/filepath"

	"golang.org/x/mod/modfile"
)

func readModule(path string) *modfile.File {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		log.Fatal(err)
	}
	defer root.Close()
	data, err := root.ReadFile(filepath.Base(path))
	if err != nil {
		log.Fatal(err)
	}
	file, err := modfile.Parse(path, data, nil)
	if err != nil {
		log.Fatal(err)
	}
	return file
}

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: align provider/go.mod")
	}
	host, provider := readModule("go.mod"), readModule(os.Args[1])
	versions := make(map[string]string)
	for _, req := range host.Require {
		versions[req.Mod.Path] = req.Mod.Version
	}
	for _, repl := range provider.Replace {
		if _, shared := versions[repl.Old.Path]; shared {
			log.Fatalf("provider replaces shared module %s", repl.Old.Path)
		}
	}
	for _, req := range provider.Require {
		path, old := req.Mod.Path, req.Mod.Version
		if version, ok := versions[path]; ok && version != old {
			// -trimpath embeds the selected version. A replace alone can
			// leave the old version selected through a transitive dependency.
			if err := provider.AddRequire(path, version); err != nil {
				log.Fatal(err)
			}
			if err := provider.AddExclude(path, old); err != nil {
				log.Fatal(err)
			}
		}
	}
	for _, repl := range host.Replace {
		if repl.New.Version == "" {
			log.Fatalf("host uses local replacement for %s", repl.Old.Path)
		}
		if err := provider.AddReplace(repl.Old.Path, repl.Old.Version, repl.New.Path, repl.New.Version); err != nil {
			log.Fatal(err)
		}
	}
	data, err := provider.Format()
	if err != nil {
		log.Fatal(err)
	}
	if _, err := os.Stdout.Write(data); err != nil {
		log.Fatal(err)
	}
}
