package services

import (
	"fmt"

	"gopkg.in/yaml.v3"

	"github.com/rollwright/waas/internal/strict"
)

// The services file's shape: every field it may set, decoded strictly, so
// that a misspelt or retired field is refused rather than ignored. A team's
// own fields go under extra, which WaaS carries and never reads.
type fileSchema struct {
	Metadata     *metadataSchema             `yaml:"metadata"`
	Repositories map[string]repositorySchema `yaml:"repositories"`
	Services     []entrySchema               `yaml:"services"`
}

type metadataSchema struct {
	Environments        []environmentSchema `yaml:"environments"`
	DefaultEnvironments []string            `yaml:"default_environments"`
	DeliverOn           *deliverOnSchema    `yaml:"deliver_on"`
	Signing             *signingSchema      `yaml:"signing"`
	readerFields        `yaml:",inline"`
}

type environmentSchema struct {
	Name               string           `yaml:"name"`
	Branch             string           `yaml:"branch"`
	Domain             string           `yaml:"domain"`
	BuildConfiguration string           `yaml:"build_configuration"`
	DeliverOn          *deliverOnSchema `yaml:"deliver_on"`
	Values             *valuesSchema    `yaml:"values"`
}

// readerFields are for the people who read the file, and extra for a
// team's own: WaaS acts on neither.
type readerFields struct {
	Description any            `yaml:"description"`
	Notes       any            `yaml:"notes"`
	Maintainer  any            `yaml:"maintainer"`
	Requires    any            `yaml:"requires"`
	Extra       map[string]any `yaml:"extra"`
}

// serviceFields are what an entry and its repository's defaults both set.
type serviceFields struct {
	Environments []string       `yaml:"environments"`
	Directory    string         `yaml:"directory"`
	Project      *projectSchema `yaml:"project"`
	NxProject    string         `yaml:"nx_project"`
	Dockerfile   string         `yaml:"dockerfile"`
	DockerTarget string         `yaml:"docker_target"`
	ServiceType  string         `yaml:"service_type"`
	Promote      *bool          `yaml:"promote"`
	Tests        []testSchema   `yaml:"tests"`
	Values       *valuesSchema  `yaml:"values"`
	readerFields `yaml:",inline"`

	// Retired fields, declared to say what replaced them.
	ProjectType any `yaml:"project_type"`
	Version     any `yaml:"version"`
}

type entrySchema struct {
	Name          string `yaml:"name"`
	Repository    string `yaml:"repository"`
	serviceFields `yaml:",inline"`
}

type repositorySchema struct {
	Branches      map[string]string `yaml:"branches"`
	serviceFields `yaml:",inline"`
}

type projectSchema struct {
	Type    string `yaml:"type"`
	Version string `yaml:"version"`
	Image   string `yaml:"image"`
}

// UnmarshalYAML takes the type alone, or the object.
func (p *projectSchema) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		p.Type = n.Value
		return nil
	}
	type plain projectSchema
	return strict.Node(n, (*plain)(p))
}

type deliverOnSchema struct {
	Merged  bool `yaml:"merged"`
	Message *struct {
		Contains   string `yaml:"contains"`
		StartsWith string `yaml:"starts_with"`
		Matches    string `yaml:"matches"`
	} `yaml:"message"`
}

// UnmarshalYAML takes a shorthand (merged, push: checked when the file is
// read), or the object of conditions.
func (d *deliverOnSchema) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		return nil
	}
	type plain deliverOnSchema
	return strict.Node(n, (*plain)(d))
}

type signingSchema struct {
	Key     string `yaml:"key"`
	Keyless *struct {
		Enabled  bool   `yaml:"enabled"`
		Identity string `yaml:"identity"`
		Issuer   string `yaml:"issuer"`
	} `yaml:"keyless"`
}

type valuesSchema struct {
	Path  string `yaml:"path"`
	Key   string `yaml:"key"`
	Image *struct {
		Tag        string `yaml:"tag"`
		Repository string `yaml:"repository"`
		Ref        string `yaml:"ref"`
		Digest     string `yaml:"digest"`
	} `yaml:"image"`
}

type testSchema struct {
	Name            string `yaml:"name"`
	Run             string `yaml:"run"`
	Jig             string `yaml:"jig"`
	Phase           string `yaml:"phase"`
	Directory       string `yaml:"directory"`
	Image           string `yaml:"image"`
	ContinueOnError bool   `yaml:"continue_on_error"`
}

// checkSchema decodes raw strictly against fileSchema: every problem the
// decoder finds, and each retired field with what replaced it.
func checkSchema(raw []byte) []string {
	var f fileSchema
	problems := strict.Problems(raw, &f)
	for i, e := range f.Services {
		problems = append(problems, e.retired(fmt.Sprintf("services[%d]", i))...)
	}
	for _, name := range sortedKeys(f.Repositories) {
		r := f.Repositories[name]
		problems = append(problems, r.retired("repositories."+name)...)
	}
	return problems
}

// retired says what replaced each retired field s sets.
func (s serviceFields) retired(at string) []string {
	var out []string
	if s.ProjectType != nil {
		out = append(out, at+".project_type is not a field: project: {type: …} replaced it")
	}
	if s.Version != nil {
		out = append(out, at+".version is not a field: project: {version: …} replaced it")
	}
	return out
}
