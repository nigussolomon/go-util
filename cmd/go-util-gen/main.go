// Command go-util-gen scaffolds a Gin service that follows the go-util demo
// structure: config / app / registry / modules / routes, plus an agent contract.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func main() {
	var err error
	switch {
	case len(os.Args) > 1 && os.Args[1] == "zod":
		err = runZod(os.Args[2:])
	case len(os.Args) > 1 && os.Args[1] == "module":
		err = runModule(os.Args[2:])
	case len(os.Args) > 1 && os.Args[1] == "client":
		err = runClient(os.Args[2:])
	case len(os.Args) > 1 && strings.HasSuffix(os.Args[1], ".go"):
		// Shorthand: go-util-gen ./internal/model/order.go
		err = runModule(os.Args[1:])
	default:
		err = run(os.Args[1:])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "go-util-gen:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("go-util-gen", flag.ContinueOnError)
	var (
		module, title, libsVersion, genVersion, localLibsDir, db, preset, out, manifest string
		withAuth, withFiles, withNotify, withPipes, withBots, withSwagger               bool
		force, dryRun, demo, noGit, noClient                                            bool
	)
	fs.StringVar(&module, "module", "", "Go module path (default github.com/example/NAME)")
	fs.StringVar(&title, "title", "", "Swagger/README title (default derived from NAME)")
	fs.StringVar(&libsVersion, "libs-version", "v0.1.22", "version for go-util library requirements")
	fs.StringVar(&genVersion, "gen-version", "v0.1.57", "generator version pinned in the generated project wrapper")
	fs.StringVar(&localLibsDir, "local-libs-dir", "", "emit replace directives to this directory instead of versions")
	fs.StringVar(&db, "db", "postgres", "postgres|sqlite")
	fs.StringVar(&preset, "preset", "", "full|minimal feature preset")
	fs.StringVar(&out, "out", "", "output directory (default NAME)")
	fs.StringVar(&manifest, "manifest", "", "regenerate from an existing go-util-gen.yaml (NAME is optional)")
	fs.BoolVar(&withAuth, "with-auth", true, "include go-auth (default true)")
	fs.BoolVar(&withFiles, "with-files", false, "include go-file")
	fs.BoolVar(&withNotify, "with-notify", false, "include go-notify")
	fs.BoolVar(&withPipes, "with-pipes", false, "include go-pipe")
	fs.BoolVar(&withBots, "with-bots", false, "include go-bot")
	fs.BoolVar(&withSwagger, "with-swagger", false, "include Swagger UI")
	fs.BoolVar(&force, "force", false, "overwrite existing files")
	fs.BoolVar(&dryRun, "dry-run", false, "list files without writing")
	fs.BoolVar(&demo, "demo", false, "internal: include the demo app's example posts module")
	fs.BoolVar(&noGit, "no-git", false, "skip git init and initial commit for a standalone project")
	fs.BoolVar(&noClient, "no-client", false, "skip the generated client monorepo (included by default)")
	// Accept the documented `new` subcommand; without it, flags + NAME work too.
	if len(args) > 0 && args[0] == "new" {
		args = args[1:]
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	changed := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { changed[f.Name] = true })
	if manifest != "" {
		loaded, err := loadManifest(manifest)
		if err != nil {
			return err
		}
		if fs.NArg() > 0 {
			loaded.Name = fs.Arg(0)
		}
		if changed["gen-version"] {
			loaded.GenVersion = genVersion
		}
		if changed["libs-version"] {
			loaded.LibsVersion = libsVersion
		}
		if changed["db"] {
			loaded.DB = db
		}
		if changed["local-libs-dir"] {
			loaded.LocalLibsDir = localLibsDir
		}
		target := out
		if target == "" {
			target = loaded.Name
		}
		if err := refreshModules(&loaded, target); err != nil {
			return err
		}
		files, err := Generate(loaded, target, force, dryRun)
		if err != nil {
			return err
		}
		fmt.Printf("regenerated %d files in %s\n", len(files), target)
		return nil
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: go-util-gen new [flags] NAME")
	}

	project := Project{
		Name:         fs.Arg(0),
		Module:       module,
		Title:        title,
		LibsVersion:  libsVersion,
		GenVersion:   genVersion,
		LocalLibsDir: localLibsDir,
		DB:           db,
		Feature:      Feature{Auth: true},
		Client: ClientConfig{
			Enabled: !noClient,
			Preset:  defaultClientPreset,
			Base:    defaultClientBase,
		},
	}
	if project.Module == "" {
		project.Module = "github.com/example/" + project.Name
	}
	if err := project.applyPreset(preset); err != nil {
		return err
	}
	if changed["with-auth"] {
		project.Feature.Auth = withAuth
	}
	// --demo is internal (used by `make gen`); fresh projects never get an entity.
	if demo {
		project.Feature.CRUD = true
	}
	if changed["with-files"] {
		project.Feature.Files = withFiles
	}
	if changed["with-notify"] {
		project.Feature.Notify = withNotify
	}
	if changed["with-pipes"] {
		project.Feature.Pipes = withPipes
	}
	if changed["with-bots"] {
		project.Feature.Bots = withBots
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
	if !noGit && !dryRun {
		if err := initStandaloneRepo(outDir); err != nil {
			return err
		}
	}
	return nil
}

// initStandaloneRepo gives a freshly generated, self-contained project a basic
// git repository and initial commit. Projects generated inside an existing repo
// (the demo app, or a re-generated project) are left alone.
func initStandaloneRepo(dir string) error {
	toplevel, err := execCommand(dir, "git", "rev-parse", "--show-toplevel")
	if err == nil {
		root := strings.TrimSpace(toplevel)
		abs, absErr := filepath.Abs(dir)
		if absErr != nil {
			return absErr
		}
		if root != abs {
			return nil // inside a larger repo (e.g. the go-util monorepo)
		}
		if _, err := execCommand(dir, "git", "rev-parse", "--verify", "HEAD"); err == nil {
			return nil // already has history
		}
	} else {
		if _, err := execCommand(dir, "git", "init"); err != nil {
			return fmt.Errorf("git init: %w", err)
		}
	}
	if _, err := execCommand(dir, "git", "add", "-A"); err != nil {
		return fmt.Errorf("git add: %w", err)
	}
	if _, err := execCommand(dir,
		"git", "-c", "user.name=go-util-gen", "-c", "user.email=go-util-gen@local",
		"commit", "-m", "Initial commit from go-util-gen"); err != nil {
		return fmt.Errorf("git commit: %w", err)
	}
	fmt.Println("created initial git commit")
	return nil
}

func execCommand(dir string, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}
