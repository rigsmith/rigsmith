package changeset

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

// Decode just the reserved mapping with YAML. Package lines still go through
// the legacy reader, including its stricter checks on names and duplicates.
func (c *Changeset) parseMetadata(block string) error {
	var fields map[string]yaml.Node
	if err := yaml.Unmarshal([]byte(block), &fields); err != nil {
		return err
	}
	m := fields["_"]
	if m.Kind != yaml.MappingNode {
		return fmt.Errorf("expected a mapping")
	}
	// Decoding checks duplicate keys even in nested maps. Keep the original
	// nodes for rendering so quoted strings and nested values retain their types.
	var values map[string]any
	if err := m.Decode(&values); err != nil {
		return err
	}
	for i := 0; i < len(m.Content); i += 2 {
		k, node := m.Content[i], m.Content[i+1]
		key := k.Value
		if key != "type" && key != "scope" {
			c.metadata = append(c.metadata, k, node)
			continue
		}
		// Decode resolves aliases, whereas an alias node's Value is its name.
		value, ok := values[key].(string)
		if !ok || node.ShortTag() != "!!str" || !validText(value) {
			return fmt.Errorf("%s must be a non-empty string without control characters", key)
		}
		// Rendering rebuilds these fields. Keep references to their original
		// scalars valid even if a field is later edited or removed.
		for _, target := range []*yaml.Node{k, node} {
			if target.Anchor != "" {
				inlineFieldAliases(m.Content[i+2:], target)
			}
		}
		if key == "type" {
			c.Breaking = strings.HasSuffix(value, "!")
			c.Type = strings.ToLower(strings.TrimSuffix(value, "!"))
			if !validText(c.Type) {
				return fmt.Errorf("missing conventional type")
			}
		} else {
			c.Scope = value
		}
	}
	return nil
}

func inlineFieldAliases(nodes []*yaml.Node, target *yaml.Node) {
	for i, n := range nodes {
		if n.Kind == yaml.AliasNode && n.Alias == target {
			nodes[i] = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: target.Value}
		} else {
			inlineFieldAliases(n.Content, target)
		}
	}
}

func validText(s string) bool {
	return strings.TrimSpace(s) != "" && utf8.ValidString(s) && strings.IndexFunc(s, unicode.IsControl) < 0
}

// Render writes resolved package bumps and retains other tools' metadata.
// The type suffix carries breaking intent independently of the bump override.
func (c *Changeset) Render() (string, error) {
	var b strings.Builder
	b.WriteString("---\n")
	seen := make(map[string]bool)
	for _, r := range c.Releases {
		if !c.BumpsResolved && r.Bump == BumpNone {
			if _, _, typed := c.EffectiveType(); typed {
				return "", fmt.Errorf("resolve the inferred bump for %q before rendering", r.Name)
			}
		}
		// The upstream schema measures package length in UTF-16 code units.
		if !validText(r.Name) || r.Name == "_" || len(utf16.Encode([]rune(r.Name))) > 214 {
			return "", fmt.Errorf("invalid or reserved changeset package name %q", r.Name)
		}
		if seen[r.Name] {
			return "", fmt.Errorf("duplicate changeset package %q", r.Name)
		}
		seen[r.Name] = true
		if r.Bump < BumpNone || r.Bump > BumpMajor {
			return "", fmt.Errorf("invalid bump for %q", r.Name)
		}
		fmt.Fprintf(&b, "%q: %s\n", r.Name, r.Bump)
	}
	if c.Type != "" || c.Scope != "" || c.Breaking || len(c.metadata) != 0 {
		typ := c.Type
		if (typ != "" || c.Breaking) && !validText(typ) || c.Scope != "" && !validText(c.Scope) {
			return "", fmt.Errorf("invalid conventional type or scope")
		}
		if c.Breaking {
			typ += "!"
		}
		fields := yaml.Node{Kind: yaml.MappingNode}
		for _, pair := range [][2]string{{"type", typ}, {"scope", c.Scope}} {
			if pair[1] != "" {
				fields.Content = append(fields.Content,
					&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: pair[0]},
					&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: pair[1]})
			}
		}
		fields.Content = append(fields.Content, c.metadata...)
		enc := yaml.NewEncoder(&b)
		enc.SetIndent(2)
		if err := enc.Encode(map[string]*yaml.Node{"_": &fields}); err != nil {
			return "", err
		}
	}
	b.WriteString("---\n\n")
	b.WriteString(c.Summary)
	return b.String(), nil
}
