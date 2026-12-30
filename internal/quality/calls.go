package quality

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"io"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const execExceptionsPath = ".quality/exec-command-exceptions.txt"

// CheckExecCommands permits only listed legacy calls outside the command packages.
func CheckExecCommands(input io.Reader, root string, output io.Writer) error {
	paths, err := readNULPaths(input)
	if err != nil {
		return err
	}
	sites, err := collectCommandSites(root, paths)
	if err != nil {
		return err
	}
	listed, err := readSetFile(filepath.Join(root, execExceptionsPath), false)
	if err != nil {
		return err
	}
	actual := make(map[string]struct{})
	for _, site := range sites {
		if !allowedCommandPath(site) {
			actual[site] = struct{}{}
		}
	}
	var problems []string
	for site := range actual {
		if _, ok := listed[site]; !ok {
			problems = append(problems, "unlisted exec.Command: "+site)
		}
	}
	for site := range listed {
		if _, ok := actual[site]; !ok {
			problems = append(problems, "stale exec.Command exception: "+site)
		}
	}
	if len(problems) > 0 {
		sort.Strings(problems)
		return errors.New("exec.Command boundary:\n" + strings.Join(problems, "\n"))
	}
	_, err = fmt.Fprintf(output, "exec.Command boundary: %d listed legacy sites; new calls restricted to internal/proc, internal/git, and internal/gh\n", len(actual))
	return err
}

func collectCommandSites(root string, paths []string) ([]string, error) {
	var sites []string
	for _, path := range paths {
		if !strings.HasSuffix(path, ".go") {
			continue
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, filepath.Join(root, filepath.FromSlash(path)), nil, parser.AllErrors)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
		alias := execImportAlias(file)
		if alias == "" {
			continue
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			index := 0
			ast.Inspect(fn.Body, func(node ast.Node) bool {
				if isExecCommand(node, alias) {
					index++
					sites = append(sites, commandSite(path, declarationName(fset, fn), index))
				}
				return true
			})
		}
		packageIndex := 0
		ast.Inspect(file, func(node ast.Node) bool {
			if _, ok := node.(*ast.FuncDecl); ok {
				return false
			}
			if isExecCommand(node, alias) {
				packageIndex++
				sites = append(sites, commandSite(path, "<package>", packageIndex))
			}
			return true
		})
	}
	sort.Strings(sites)
	return sites, nil
}

func execImportAlias(file *ast.File) string {
	for _, spec := range file.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil || path != "os/exec" {
			continue
		}
		if spec.Name != nil {
			return spec.Name.Name
		}
		return "exec"
	}
	return ""
}

func isExecCommand(node ast.Node, alias string) bool {
	call, ok := node.(*ast.CallExpr)
	if !ok {
		return false
	}
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != "Command" {
		return false
	}
	ident, ok := selector.X.(*ast.Ident)
	return ok && ident.Name == alias
}

func declarationName(fset *token.FileSet, fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return fn.Name.Name
	}
	var receiver bytes.Buffer
	if err := format.Node(&receiver, fset, fn.Recv.List[0].Type); err != nil {
		return fn.Name.Name
	}
	return receiver.String() + "." + fn.Name.Name
}

func commandSite(path, function string, index int) string {
	return filepath.ToSlash(path) + "#" + function + "#" + strconv.Itoa(index)
}

func allowedCommandPath(site string) bool {
	path, _, _ := strings.Cut(site, "#")
	for _, dir := range []string{"internal/proc/", "internal/git/", "internal/gh/"} {
		if strings.HasPrefix(path, dir) {
			return true
		}
	}
	return false
}
