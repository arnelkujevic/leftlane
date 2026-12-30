package quality

import (
	"bytes"
	"crypto/sha256"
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

// CheckExecCommands permits only listed, unchanged legacy calls outside the command packages.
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
			kind := "exec.Command"
			if strings.Contains(site, "#value#") {
				kind = "exec.Command function value"
			}
			problems = append(problems, "unlisted "+kind+": "+site)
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
			found, err := collectCommandSitesInNode(fset, fn.Body, alias, path, declarationName(fset, fn), false)
			if err != nil {
				return nil, err
			}
			sites = append(sites, found...)
		}
		found, err := collectCommandSitesInNode(fset, file, alias, path, "<package>", true)
		if err != nil {
			return nil, err
		}
		sites = append(sites, found...)
	}
	sort.Strings(sites)
	return sites, nil
}

func collectCommandSitesInNode(fset *token.FileSet, root ast.Node, alias, path, function string, skipFuncDecls bool) ([]string, error) {
	var calls []*ast.CallExpr
	directReferences := make(map[ast.Node]struct{})
	ast.Inspect(root, func(node ast.Node) bool {
		if skipFuncDecls {
			if _, ok := node.(*ast.FuncDecl); ok {
				return false
			}
		}
		call, ok := node.(*ast.CallExpr)
		if ok && isExecCommandCall(call, alias) {
			calls = append(calls, call)
			directReferences[call.Fun] = struct{}{}
		}
		return true
	})

	sites := make([]string, 0, len(calls))
	for index, call := range calls {
		fingerprint, err := commandFingerprint(fset, call)
		if err != nil {
			return nil, fmt.Errorf("format exec.Command in %s: %w", path, err)
		}
		sites = append(sites, commandSite(path, function, "call", index+1, fingerprint))
	}

	var values []ast.Node
	ast.Inspect(root, func(node ast.Node) bool {
		if skipFuncDecls {
			if _, ok := node.(*ast.FuncDecl); ok {
				return false
			}
		}
		if !isExecCommandReference(node, alias) {
			return true
		}
		if _, direct := directReferences[node]; direct {
			return true
		}
		values = append(values, node)
		return true
	})
	for index, value := range values {
		fingerprint, err := commandFingerprint(fset, value)
		if err != nil {
			return nil, fmt.Errorf("format exec.Command function value in %s: %w", path, err)
		}
		sites = append(sites, commandSite(path, function, "value", index+1, fingerprint))
	}
	return sites, nil
}

func execImportAlias(file *ast.File) string {
	for _, spec := range file.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil || path != "os/exec" {
			continue
		}
		if spec.Name != nil {
			if spec.Name.Name == "_" {
				return ""
			}
			return spec.Name.Name
		}
		return "exec"
	}
	return ""
}

func isExecCommandCall(call *ast.CallExpr, alias string) bool {
	return isExecCommandReference(call.Fun, alias)
}

func isExecCommandReference(node ast.Node, alias string) bool {
	switch reference := node.(type) {
	case *ast.SelectorExpr:
		if alias == "." || reference.Sel.Name != "Command" {
			return false
		}
		ident, ok := reference.X.(*ast.Ident)
		return ok && ident.Name == alias
	case *ast.Ident:
		return alias == "." && reference.Name == "Command"
	default:
		return false
	}
}

func commandFingerprint(fset *token.FileSet, node ast.Node) (string, error) {
	// Bind each exception to its normalized Go expression, not just its ordinal.
	var source bytes.Buffer
	if err := format.Node(&source, fset, node); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(source.Bytes())), nil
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

func commandSite(path, function, kind string, index int, fingerprint string) string {
	return filepath.ToSlash(path) + "#" + function + "#" + kind + "#" + strconv.Itoa(index) + "#" + fingerprint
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
