// Package gitops edits Kustomize overlays in a git checkout and commits the change.
package gitops

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Repo is a local checkout whose overlays live at <Dir>/<Overlays>/<stage>/kustomization.yaml.
type Repo struct {
	Dir      string
	Overlays string
}

// SetTag sets newTag on the image named image in the stage overlay and commits it.
// It returns the previous tag. If the tag is already set it commits nothing.
func (r Repo) SetTag(stage, image, tag string) (prev string, err error) {
	path := filepath.Join(r.Dir, r.Overlays, stage, "kustomization.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	entry := findImage(&doc, image)
	if entry == nil {
		return "", fmt.Errorf("%s: no images entry named %q", path, image)
	}
	tagNode := mapValue(entry, "newTag")
	if tagNode == nil {
		entry.Content = append(entry.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Value: "newTag"},
			&yaml.Node{Kind: yaml.ScalarNode, Value: tag, Style: yaml.DoubleQuotedStyle})
		return "", r.write(path, raw, &doc, stage, image, tag)
	}
	prev = tagNode.Value
	if prev == tag {
		return prev, nil
	}
	tagNode.Value, tagNode.Style = tag, yaml.DoubleQuotedStyle
	return prev, r.write(path, raw, &doc, stage, image, tag)
}

// Tag reads the current tag for image in the stage overlay.
func (r Repo) Tag(stage, image string) (string, error) {
	path := filepath.Join(r.Dir, r.Overlays, stage, "kustomization.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return "", err
	}
	entry := findImage(&doc, image)
	if entry == nil {
		return "", fmt.Errorf("no images entry named %q", image)
	}
	if n := mapValue(entry, "newTag"); n != nil {
		return n.Value, nil
	}
	return "", nil
}

func (r Repo) write(path string, orig []byte, doc *yaml.Node, stage, image, tag string) error {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return err
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		return err
	}
	rel, _ := filepath.Rel(r.Dir, path)
	err := r.git("add", rel)
	if err == nil {
		err = r.git("commit", "-q", "-m", fmt.Sprintf("%s: set %s to %s", stage, image, tag))
	}
	if err != nil {
		// Put the file back. Otherwise a retry would see the new tag, commit nothing
		// and report success for a change that was never committed.
		_ = os.WriteFile(path, orig, 0o644)
		_ = r.git("reset", "-q", "--", rel)
		return err
	}
	return nil
}

func (r Repo) git(args ...string) error {
	cmd := exec.Command("git", args...)
	cmd.Dir = r.Dir
	cmd.Env = append(cleanEnv(),
		"GIT_AUTHOR_NAME=deploy-hub", "GIT_AUTHOR_EMAIL=deploy-hub@localhost",
		"GIT_COMMITTER_NAME=deploy-hub", "GIT_COMMITTER_EMAIL=deploy-hub@localhost")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git %v: %v: %s", args, err, bytes.TrimSpace(out))
	}
	return nil
}

func findImage(doc *yaml.Node, name string) *yaml.Node {
	if len(doc.Content) == 0 {
		return nil
	}
	images := mapValue(doc.Content[0], "images")
	if images == nil {
		return nil
	}
	for _, e := range images.Content {
		if n := mapValue(e, "name"); n != nil && n.Value == name {
			return e
		}
	}
	return nil
}

func mapValue(m *yaml.Node, key string) *yaml.Node {
	if m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

// cleanEnv drops GIT_* so a stray GIT_DIR or GIT_INDEX_FILE in the service's
// environment cannot point git at a different repository than r.Dir.
func cleanEnv() []string {
	var out []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			out = append(out, kv)
		}
	}
	return out
}
