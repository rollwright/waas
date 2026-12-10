package services

import (
	"fmt"

	"github.com/rollwright/waas/internal/config"
)

// Plan is what a push delivers: the environment its branch takes, and the
// repository's services there.
type Plan struct {
	Route
	// Monorepo says the repository delivers as a monorepo.
	Monorepo bool `json:"monorepo"`
	// Service is the polyrepo's service name, "" for a monorepo.
	Service string `json:"service"`
	// Source is the file the services came from, "" when delivered by name.
	Source string `json:"source"`
	// Services are the services delivering to the environment, each over its
	// repository's defaults; empty when the branch delivers nowhere. Each
	// carries "delivery_name", its values key and image name (Key), "gitops",
	// the Target its image is written to, and, when the environment promotes
	// from another, "gitops_from", the Target its image is read from there,
	// and "delivery_name_from", its delivery name there.
	// An online plan adds what each will do: "action", "current", "next",
	// "reason", and "preflight" once its pushes were checked.
	Services Entries `json:"services"`
	// Online says the plan looked at the GitOps repository and the
	// registry: Services say what each will do, and Work is what changes.
	Online bool `json:"online"`
	// Tag is the image tag an online plan decided with: deliveries from the
	// plan build it, where their own run's number could differ (a GitLab
	// child pipeline's).
	Tag string `json:"tag,omitempty"`
	// Signing is how the images are signed; nil, not at all.
	Signing *Signing `json:"signing,omitempty"`
	// Config is the GitOps repository's waas.yaml, for the deliveries to
	// apply as the plan did; nil when it has none.
	Config *config.Config `json:"config,omitempty"`
	// Matrix is everything Resolve found, for the outputs per environment.
	Matrix *Matrix `json:"-"`
}

// Actions an online plan gives a service.
const (
	// Unchanged: the values hold the image already; nothing delivers.
	Unchanged = "unchanged"
	// Promote: the environment before runs an image of this commit.
	Promote = "promote"
	// Build: a new image is built.
	Build = "build"
)

// Key is a service's values key and image name in an environment of
// domain: <name>-<domain>, or name alone without a domain.
func Key(name, domain string) string {
	if domain == "" {
		return name
	}
	return name + "-" + domain
}

// Unchanged says why an online plan changes nothing: what the environment
// runs already, naming the service when there is one.
func (p *Plan) Unchanged() string {
	if len(p.Services) == 1 {
		return p.Services[0].Name() + " in " + p.Name + " runs this image already"
	}
	return p.Name + " runs every image already"
}

// Work are the services that change: those whose action isn't Unchanged,
// every service for an offline plan.
func (p *Plan) Work() Entries {
	out := Entries{}
	for _, e := range p.Services {
		if e.Change().Action != Unchanged {
			out = append(out, e)
		}
	}
	return out
}

// Total is how many services take an action.
type Total struct {
	Action string
	N      int
}

// Totals are how many services take each action an online plan gives, in
// the order shown: "1 to build, 0 to promote, 2 unchanged".
func (p *Plan) Totals() []Total {
	n := map[string]int{}
	for _, e := range p.Services {
		n[e.Change().Action]++
	}
	return []Total{{Build, n[Build]}, {Promote, n[Promote]}, {Unchanged, n[Unchanged]}}
}

// PlanPush resolves what r's repository delivers and routes branch through
// its environments (Resolve's routes).
func PlanPush(r Request, branch string) (*Plan, error) {
	r.Environments = nil
	m, err := Resolve(r)
	if err != nil {
		return nil, err
	}
	route, err := RouteBranch(m.Routes, branch)
	if err != nil {
		return nil, err
	}
	p := &Plan{Route: route, Monorepo: m.Monorepo, Service: m.Service, Source: m.Source, Services: Entries{}, Signing: m.Signing, Matrix: m}
	if !route.Deliver {
		return p, nil
	}
	for _, e := range m.Environments[route.Name] {
		withTargets, err := targets(m.File, route, e)
		if err != nil {
			return nil, err
		}
		p.Services = append(p.Services, withTargets)
	}
	return p, nil
}

// Commit is what Admit knows of the commit pushed.
type Commit struct {
	// Message is its message.
	Message string
	// Merged says whether it is the one a merged pull or merge request
	// made; asked only when the rule needs it, after the message.
	Merged func() (bool, error)
}

// Admit applies the environment's deliver_on to the commit pushed: it
// delivers when it meets every condition. One that doesn't delivers nowhere: Deliver false
// and no services. Trigger says why, either way. A plan that delivers
// nowhere already is left as it is.
func (p *Plan) Admit(c Commit) error {
	if !p.Deliver {
		return nil
	}
	on := DefaultDeliverOn
	if p.DeliverOn != nil {
		on = *p.DeliverOn
	}
	if !on.Merged && on.Message == nil {
		p.Trigger = p.Name + " delivers on every push"
		return nil
	}
	refuse := func(why string) {
		p.Deliver, p.Services = false, Entries{}
		p.Trigger = why + ": " + p.Name + " delivers on " + on.String()
	}
	if why := on.Message.Mismatch(c.Message); why != "" {
		refuse(why)
		return nil
	}
	if on.Merged {
		merged, err := c.Merged()
		if err != nil {
			return fmt.Errorf("asking whether this push merged a pull request: %w", err)
		}
		if !merged {
			refuse("not a merged pull or merge request")
			return nil
		}
	}
	p.Trigger = p.Name + " delivers on " + on.String() + ": this push is one"
	return nil
}

// targets is a copy of e with "gitops", where it is written in route's
// environment, and "gitops_from", where it is read in the one route promotes
// from.
func targets(f *File, route Route, e Entry) (Entry, error) {
	out := make(Entry, len(e)+3)
	for k, v := range e {
		out[k] = v
	}
	out[fieldDeliveryName] = Key(e.Name(), route.Domain)
	to, err := f.TargetFor(route.Environment, e)
	if err != nil {
		return nil, err
	}
	out[fieldGitOps] = to
	if route.PromoteFrom != nil {
		from, err := f.TargetFor(*route.PromoteFrom, e)
		if err != nil {
			return nil, err
		}
		out[fieldGitOpsFrom] = from
		out[fieldFromName] = Key(e.Name(), route.PromoteFrom.Domain)
	}
	return out, nil
}
