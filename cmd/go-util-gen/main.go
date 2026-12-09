// Command go-util-gen scaffolds a Gin service that follows the go-util demo
// structure: config / app / registry / modules / routes, plus an agent contract.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "go-util-gen:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("go-util-gen", flag.ContinueOnError)
	var (
		module, title, libsVersion, localLibsDir, db, preset, out string
		withAuth, withCRUD, withFiles, withPipes, withSwagger     bool
		force, dryRun                                             bool
	)
	fs.StringVar(&module, "module", "", "Go module path (default github.com/example/NAME)")
	fs.StringVar(&title, "title", "", "Swagger/README title (default derived from NAME)")
	fs.StringVar(&libsVersion, "libs-version", "v0.1.1", "version for go-util library requirements")
	fs.StringVar(&localLibsDir, "local-libs-dir", "", "emit replace directives to this directory instead of versions")
	fs.StringVar(&db, "db", "postgres", "postgres|sqlite")
	fs.StringVar(&preset, "preset", "", "full|minimal feature preset")
	fs.StringVar(&out, "out", "", "output directory (default NAME)")
	fs.BoolVar(&withAuth, "with-auth", true, "include go-auth (default true)")
	fs.BoolVar(&withCRUD, "with-crud", false, "include a CRUD module")
	fs.BoolVar(&withFiles, "with-files", false, "include go-file")
	fs.BoolVar(&withPipes, "with-pipes", false, "include go-pipe")
	fs.BoolVar(&withSwagger, "with-swagger", false, "include Swagger UI")
	fs.BoolVar(&force, "force", false, "overwrite existing files")
	fs.BoolVar(&dryRun, "dry-run", false, "list files without writing")
	// Accept the documented `new` subcommand; without it, flags + NAME work too.
	if len(args) > 0 && args[0] == "new" {
		args = args[1:]
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: go-util-gen new [flags] NAME")
	}

	project := Project{
		Name:         fs.Arg(0),
		Module:       module,
		Title:        title,
		LibsVersion:  libsVersion,
		LocalLibsDir: localLibsDir,
		DB:           db,
		Feature:      Feature{Auth: true},
	}
	if project.Module == "" {
		project.Module = "github.com/example/" + project.Name
	}
	if err := project.applyPreset(preset); err != nil {
		return err
	}
	changed := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { changed[f.Name] = true })
	if changed["with-auth"] {
		project.Feature.Auth = withAuth
	}
	if changed["with-crud"] {
		project.Feature.CRUD = withCRUD
	}
	if changed["with-files"] {
		project.Feature.Files = withFiles
	}
	if changed["with-pipes"] {
		project.Feature.Pipes = withPipes
	}
	if changed["with-swagger"] {
		project.Feature.Swagger = withSwagger
	}
	if project.Title == "" {
		project.Title = titleFromName(project.Name)
	}

	outDir := out
	if outDir == "" {
		outDir = project.Name
	}
	if !dryRun {
		if err := os.MkdirAll(outDir, 0o755); err != nil {
			return err
		}
	}
	files, err := Generate(project, outDir, force, dryRun)
	if err != nil {
		return err
	}
	verb := "created"
	if dryRun {
		verb = "would create"
	}
	abs, _ := filepath.Abs(outDir)
	fmt.Printf("%s %d files in %s\n", verb, len(files), abs)
	for _, file := range files {
		fmt.Println("  " + file)
	}
	return nil
}
