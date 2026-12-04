package compliance

import (
	"cmp"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclparse"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

// terraformBlocks are the top-level blocks a resource address can name.
var terraformBlocks = &hcl.BodySchema{Blocks: []hcl.BlockHeaderSchema{
	{Type: "resource", LabelNames: []string{"type", "name"}},
	{Type: "data", LabelNames: []string{"type", "name"}},
}}

// LocateTerraform points each result about a Terraform or OpenTofu resource
// at the block that declares it. A result is about a resource when it has a
// logical location of kind "resource" holding the resource's address, such
// as module.db.aws_db_instance.main[0]. dir is the root module, after `init`,
// and the file of each located result is given relative to root. A result
// whose resource can't be found, or is declared outside root, keeps the
// location the scanner gave it. LocateTerraform returns how many results it
// located.
func (p *Predicate) LocateTerraform(dir, root string) (int, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return 0, err
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return 0, err
	}
	modules, err := terraformModules(dir)
	if err != nil {
		return 0, err
	}

	declared := map[string]map[string]*PhysicalLocation{}
	located := 0
	for i := range p.Results.Runs {
		results := p.Results.Runs[i].Results
		for j := range results {
			if loc := locateTerraformResult(results[j], modules, declared, root); loc != nil {
				results[j].Locations[0].PhysicalLocation = loc
				located++
			}
		}
	}
	return located, nil
}

func locateTerraformResult(r Result, modules map[string]string, declared map[string]map[string]*PhysicalLocation, root string) *PhysicalLocation {
	if len(r.Locations) == 0 {
		return nil
	}
	for _, ll := range r.Locations[0].LogicalLocations {
		if ll.Kind != "resource" {
			continue
		}
		module, block, ok := parseTerraformAddress(cmp.Or(ll.FullyQualifiedName, ll.Name))
		if !ok {
			continue
		}
		dir, ok := modules[module]
		if !ok {
			continue
		}
		if declared[dir] == nil {
			declared[dir] = terraformDeclarations(dir, root)
		}
		if loc := declared[dir][block]; loc != nil {
			region := *loc.Region
			return &PhysicalLocation{ArtifactLocation: loc.ArtifactLocation, Region: &region}
		}
	}
	return nil
}

// terraformModules maps each module's key, such as "db.child" for
// module.db.module.child, to its directory, from the manifest `init` writes.
// The root module's key is "".
func terraformModules(dir string) (map[string]string, error) {
	modules := map[string]string{"": dir}
	data, err := os.ReadFile(filepath.Join(dir, ".terraform", "modules", "modules.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return modules, nil
	}
	if err != nil {
		return nil, err
	}
	var manifest struct {
		Modules []struct {
			Key string `json:"Key"`
			Dir string `json:"Dir"`
		} `json:"Modules"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, err
	}
	for _, m := range manifest.Modules {
		if m.Key != "" && m.Dir != "" {
			modules[m.Key] = filepath.Join(dir, filepath.FromSlash(m.Dir))
		}
	}
	return modules, nil
}

// terraformDeclarations finds the resource and data blocks a module
// declares, keyed by "type.name" or "data.type.name". Files that don't parse
// are read as far as they do. Override files only amend blocks declared
// elsewhere, so they are skipped, as is a .tf file that OpenTofu ignores
// for a .tofu file of the same name.
func terraformDeclarations(dir, root string) map[string]*PhysicalLocation {
	declared := map[string]*PhysicalLocation{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return declared
	}
	names := map[string]bool{}
	for _, e := range entries {
		names[e.Name()] = true
	}
	parser := hclparse.NewParser()
	for _, e := range entries {
		name := e.Name()
		stem, isJSON, ok := terraformFile(name)
		if e.IsDir() || !ok || stem == "override" || strings.HasSuffix(stem, "_override") {
			continue
		}
		if strings.HasSuffix(name, ".tf") && names[stem+".tofu"] || strings.HasSuffix(name, ".tf.json") && names[stem+".tofu.json"] {
			continue
		}
		rel, err := filepath.Rel(root, filepath.Join(dir, name))
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}

		var file *hcl.File
		if isJSON {
			file, _ = parser.ParseJSONFile(filepath.Join(dir, name))
		} else {
			file, _ = parser.ParseHCLFile(filepath.Join(dir, name))
		}
		if file == nil || file.Body == nil {
			continue
		}
		content, _, _ := file.Body.PartialContent(terraformBlocks)
		if content == nil {
			continue
		}
		for _, b := range content.Blocks {
			key := b.Labels[0] + "." + b.Labels[1]
			if b.Type == "data" {
				key = "data." + key
			}
			if declared[key] != nil {
				continue
			}
			region := &Region{StartLine: b.DefRange.Start.Line}
			if body, ok := b.Body.(*hclsyntax.Body); ok {
				region.EndLine = body.SrcRange.End.Line
			}
			declared[key] = &PhysicalLocation{
				ArtifactLocation: ArtifactLocation{URI: escapePath(filepath.ToSlash(rel))},
				Region:           region,
			}
		}
	}
	return declared
}

// terraformFile returns the name of a configuration file without its
// extension, and whether it is JSON.
func terraformFile(name string) (stem string, isJSON, ok bool) {
	for _, ext := range []string{".tf.json", ".tofu.json"} {
		if strings.HasSuffix(name, ext) {
			return strings.TrimSuffix(name, ext), true, true
		}
	}
	for _, ext := range []string{".tf", ".tofu"} {
		if strings.HasSuffix(name, ext) {
			return strings.TrimSuffix(name, ext), false, true
		}
	}
	return "", false, false
}

// parseTerraformAddress splits a resource address, such as
// module.db["a"].module.child.data.aws_ami.this[0], into its module key,
// "db.child", and its block, "data.aws_ami.this".
func parseTerraformAddress(address string) (module, block string, ok bool) {
	parts := splitTerraformAddress(address)
	if parts == nil {
		return "", "", false
	}
	var modules []string
	for len(parts) >= 2 && parts[0] == "module" {
		modules = append(modules, parts[1])
		parts = parts[2:]
	}
	if len(parts) == 3 && parts[0] == "data" {
		return strings.Join(modules, "."), strings.Join(parts, "."), true
	}
	if len(parts) == 2 && parts[0] != "data" && parts[0] != "module" {
		return strings.Join(modules, "."), strings.Join(parts, "."), true
	}
	return "", "", false
}

// splitTerraformAddress splits an address on the dots outside instance keys,
// and drops the keys. It returns nil for an empty or malformed address.
func splitTerraformAddress(address string) []string {
	var parts []string
	var part strings.Builder
	depth, quoted, escaped := 0, false, false
	for _, c := range address {
		switch {
		case quoted:
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				quoted = false
			}
		case c == '"' && depth > 0:
			quoted = true
		case c == '[':
			depth++
		case c == ']':
			if depth == 0 {
				return nil
			}
			depth--
		case depth > 0:
		case c == '.':
			if part.Len() == 0 {
				return nil
			}
			parts = append(parts, part.String())
			part.Reset()
		default:
			part.WriteRune(c)
		}
	}
	if depth != 0 || quoted || part.Len() == 0 {
		return nil
	}
	return append(parts, part.String())
}
