package httpapi

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/store"
)

type catalogApplyInput struct {
	DryRun      bool                     `json:"dry_run,omitempty"`
	Project     catalogProject           `json:"project"`
	Collections []catalogCollectionInput `json:"collections,omitempty"`
	Commands    []catalogCommandInput    `json:"commands,omitempty"`
	Stacks      []catalogStackInput      `json:"stacks,omitempty"`
}
type catalogProject struct {
	ID       string `json:"id,omitempty"`
	Name     string `json:"name"`
	RootPath string `json:"root_path"`
}
type catalogCollectionInput struct {
	Key       string `json:"key"`
	Name      string `json:"name"`
	ParentKey string `json:"parent_key,omitempty"`
	SortOrder int    `json:"sort_order,omitempty"`
}
type catalogCommandInput struct {
	Key               string                    `json:"key,omitempty"`
	Name              string                    `json:"name"`
	Description       string                    `json:"description,omitempty"`
	Command           string                    `json:"command"`
	Cwd               string                    `json:"cwd"`
	Shell             string                    `json:"shell,omitempty"`
	Kind              string                    `json:"kind"`
	CollectionKey     string                    `json:"collection_key,omitempty"`
	Env               map[string]string         `json:"env,omitempty"`
	ExpectedPorts     []domain.ExpectedPort     `json:"expected_ports,omitempty"`
	Tags              []string                  `json:"tags,omitempty"`
	ConcurrencyPolicy string                    `json:"concurrency_policy,omitempty"`
	Favorite          bool                      `json:"favorite,omitempty"`
	DiscoverySource   string                    `json:"discovery_source,omitempty"`
	LifecycleMode     string                    `json:"lifecycle_mode,omitempty"`
	StopCommand       string                    `json:"stop_command,omitempty"`
	RestartCommand    string                    `json:"restart_command,omitempty"`
	Parameters        []domain.CommandParameter `json:"parameters,omitempty"`
	Driver            string                    `json:"driver,omitempty"`
	Docker            *domain.DockerSpec        `json:"docker,omitempty"`
}
type catalogStackInput struct {
	Key             string                       `json:"key,omitempty"`
	Name            string                       `json:"name"`
	Description     string                       `json:"description,omitempty"`
	CollectionKey   string                       `json:"collection_key,omitempty"`
	CommandKeys     []string                     `json:"command_keys,omitempty"`
	Members         []catalogStackMemberInput    `json:"members,omitempty"`
	StartStrategy   string                       `json:"start_strategy,omitempty"`
	FailurePolicy   string                       `json:"failure_policy,omitempty"`
	Favorite        bool                         `json:"favorite,omitempty"`
	DependsOnStacks []domain.StackPrerequisite   `json:"depends_on_stacks,omitempty"`
	Environment     string                       `json:"environment,omitempty"`
	Env             map[string]map[string]string `json:"env,omitempty"`
}
type catalogStackMemberInput struct {
	CommandKey    string            `json:"command_key"`
	DependsOnKeys []string          `json:"depends_on,omitempty"`
	WaitFor       string            `json:"wait_for,omitempty"`
	WaitTimeoutMS int               `json:"wait_timeout_ms,omitempty"`
	Environment   string            `json:"environment,omitempty"`
	Env           map[string]string `json:"env,omitempty"`
}

func (s *Server) catalogAPI(w http.ResponseWriter, r *http.Request, parts []string) {
	if len(parts) != 1 || parts[0] != "apply" {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if r.Method != http.MethodPost {
		method(w)
		return
	}
	var input catalogApplyInput
	if !decode(w, r, &input) {
		return
	}
	bundle, err := s.validateCatalogInput(r, &input)
	if err != nil {
		writeCommandError(w, err)
		return
	}
	result, err := s.store.ApplyCatalog(r.Context(), bundle, input.DryRun)
	if err != nil {
		var conflict *store.CatalogConflictError
		if errors.As(err, &conflict) {
			writeJSON(w, http.StatusConflict, conflict.Result)
			return
		}
		fail(w, err)
		return
	}
	if !input.DryRun {
		s.catalog("catalog.applied", result)
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) validateCatalogInput(r *http.Request, input *catalogApplyInput) (store.CatalogBundle, error) {
	var out store.CatalogBundle
	input.Project.Name = strings.TrimSpace(input.Project.Name)
	if input.Project.Name == "" || strings.TrimSpace(input.Project.RootPath) == "" {
		return out, errors.New("project.name and project.root_path are required")
	}
	root, err := existingDir(input.Project.RootPath)
	if err != nil {
		return out, err
	}
	out.Project = domain.Project{ID: strings.TrimSpace(input.Project.ID), Name: input.Project.Name, RootPath: root}
	if len(input.Collections) > 500 || len(input.Commands) > 500 || len(input.Stacks) > 200 {
		return out, errors.New("catalog apply exceeds item limits")
	}
	collectionKeys := map[string]bool{}
	for _, v := range input.Collections {
		v.Key = strings.TrimSpace(v.Key)
		v.Name = strings.TrimSpace(v.Name)
		if v.Key == "" || v.Name == "" {
			return out, errors.New("collection key and name are required")
		}
		if len(v.Key) > 128 || len(v.Name) > 200 {
			return out, errors.New("collection key or name is too long")
		}
		if collectionKeys[v.Key] {
			return out, errors.New("duplicate collection key: " + v.Key)
		}
		collectionKeys[v.Key] = true
		out.Collections = append(out.Collections, store.CatalogCollection{Key: v.Key, Name: v.Name, ParentKey: strings.TrimSpace(v.ParentKey), SortOrder: v.SortOrder})
	}
	for _, v := range input.Collections {
		if v.ParentKey != "" && !collectionKeys[v.ParentKey] {
			return out, errors.New("unknown collection parent_key: " + v.ParentKey)
		}
	}
	overlap, err := s.newCatalogOverlap(r.Context(), out.Project)
	if err != nil {
		return out, err
	}
	dockerKeys := map[string]bool{}
	commandKeys := map[string]bool{}
	for _, v := range input.Commands {
		v.Key = strings.TrimSpace(v.Key)
		if v.Key != "" {
			if commandKeys[v.Key] {
				return out, errors.New("duplicate command key: " + v.Key)
			}
			commandKeys[v.Key] = true
		}
		if v.CollectionKey != "" && !collectionKeys[v.CollectionKey] {
			return out, errors.New("unknown command collection_key: " + v.CollectionKey)
		}
		cwd, err := existingDir(v.Cwd)
		if err != nil {
			return out, err
		}
		if !pathWithin(root, cwd) {
			return out, errors.New("command cwd must be inside project.root_path")
		}
		c := domain.CommandDefinition{Name: strings.TrimSpace(v.Name), Description: strings.TrimSpace(v.Description), Command: strings.TrimSpace(v.Command), Cwd: cwd, Shell: strings.TrimSpace(v.Shell), Kind: strings.TrimSpace(v.Kind), ConcurrencyPolicy: strings.TrimSpace(v.ConcurrencyPolicy), Env: v.Env, ExpectedPorts: v.ExpectedPorts, Tags: v.Tags, Favorite: v.Favorite, DiscoverySource: strings.TrimSpace(v.DiscoverySource), LifecycleMode: strings.TrimSpace(v.LifecycleMode), StopCommand: strings.TrimSpace(v.StopCommand), RestartCommand: strings.TrimSpace(v.RestartCommand), Parameters: v.Parameters, Driver: strings.TrimSpace(v.Driver), Docker: v.Docker}
		defaultsCommand(&c)
		if err = s.prepareDockerFields(r.Context(), &c); err != nil {
			return out, err
		}
		if err = overlap.check(v.Key, c); err != nil {
			return out, err
		}
		if c.Driver == domain.DriverDocker && v.Key != "" {
			dockerKeys[v.Key] = true
		}
		if err = validateCommand(&c); err != nil {
			return out, err
		}
		out.Commands = append(out.Commands, store.CatalogCommand{Key: v.Key, CollectionKey: v.CollectionKey, Definition: c})
	}
	stackKeys := map[string]bool{}
	for _, v := range input.Stacks {
		v.Key = strings.TrimSpace(v.Key)
		if v.Key != "" {
			if stackKeys[v.Key] {
				return out, errors.New("duplicate stack key: " + v.Key)
			}
			stackKeys[v.Key] = true
		}
		if strings.TrimSpace(v.Name) == "" {
			return out, errors.New("stack name is required")
		}
		if v.CollectionKey != "" && !collectionKeys[v.CollectionKey] {
			return out, errors.New("unknown stack collection_key: " + v.CollectionKey)
		}
		if len(v.CommandKeys) == 0 && len(v.Members) == 0 {
			return out, errors.New("stack command_keys or members must not be empty")
		}
		if len(v.CommandKeys) > 0 && len(v.Members) > 0 {
			return out, errors.New("stack must use command_keys or members, not both")
		}
		seen := map[string]bool{}
		memberKeys := v.CommandKeys
		if len(v.Members) > 0 {
			memberKeys = make([]string, len(v.Members))
			for i := range v.Members {
				memberKeys[i] = v.Members[i].CommandKey
			}
		}
		for _, key := range memberKeys {
			if strings.TrimSpace(key) == "" || seen[key] {
				return out, errors.New("stack member command keys must be unique and non-empty")
			}
			seen[key] = true
		}
		catalogMembers := make([]store.CatalogStackMember, 0, len(v.Members))
		dependencies := map[string][]string{}
		for _, member := range v.Members {
			if member.WaitFor != "" && member.WaitFor != "spawn" && member.WaitFor != "ready" && member.WaitFor != "exit" {
				return out, errors.New("invalid stack member wait_for")
			}
			if member.WaitFor == "exit" && dockerKeys[member.CommandKey] {
				return out, errors.New(errDockerWaitForExit)
			}
			if member.WaitTimeoutMS != 0 && (member.WaitTimeoutMS < 100 || member.WaitTimeoutMS > 600000) {
				return out, errors.New("stack member wait_timeout_ms must be between 100 and 600000")
			}
			depSeen := map[string]bool{}
			for _, dependency := range member.DependsOnKeys {
				if !seen[dependency] {
					return out, errors.New("unknown stack dependency command_key: " + dependency)
				}
				if dependency == member.CommandKey {
					return out, errors.New("stack member cannot depend on itself")
				}
				if depSeen[dependency] {
					return out, errors.New("duplicate stack dependency command_key: " + dependency)
				}
				depSeen[dependency] = true
			}
			dependencies[member.CommandKey] = member.DependsOnKeys
			catalogMembers = append(catalogMembers, store.CatalogStackMember{CommandKey: member.CommandKey, DependsOnKeys: member.DependsOnKeys, WaitFor: member.WaitFor, WaitTimeoutMS: member.WaitTimeoutMS, Environment: member.Environment, Env: member.Env})
		}
		visiting, visited := map[string]bool{}, map[string]bool{}
		var visit func(string) error
		visit = func(key string) error {
			if visiting[key] {
				return errors.New("stack dependency cycle includes command_key: " + key)
			}
			if visited[key] {
				return nil
			}
			visiting[key] = true
			for _, dependency := range dependencies[key] {
				if err := visit(dependency); err != nil {
					return err
				}
			}
			delete(visiting, key)
			visited[key] = true
			return nil
		}
		for key := range dependencies {
			if err := visit(key); err != nil {
				return out, err
			}
		}
		st := domain.Stack{Name: strings.TrimSpace(v.Name), Description: strings.TrimSpace(v.Description), StartStrategy: strings.TrimSpace(v.StartStrategy), FailurePolicy: strings.TrimSpace(v.FailurePolicy), Favorite: v.Favorite, DependsOnStacks: v.DependsOnStacks, Environment: v.Environment, Env: v.Env}
		defaultsStack(&st)
		if st.StartStrategy != "parallel" && st.StartStrategy != "sequential" {
			return out, errors.New("invalid stack start_strategy")
		}
		if st.FailurePolicy != "continue" && st.FailurePolicy != "stop" {
			return out, errors.New("invalid stack failure_policy")
		}
		if err := validateStackPrerequisites(r.Context(), s.store, &st); err != nil {
			return out, err
		}
		out.Stacks = append(out.Stacks, store.CatalogStack{Key: v.Key, CollectionKey: v.CollectionKey, CommandKeys: v.CommandKeys, Members: catalogMembers, Definition: st})
	}
	return out, nil
}
func existingDir(v string) (string, error) {
	p := canonicalPath(strings.TrimSpace(v))
	info, err := os.Stat(p)
	if err != nil {
		return "", errors.New("directory does not exist: " + p)
	}
	if !info.IsDir() {
		return "", errors.New("path is not a directory: " + p)
	}
	return p, nil
}
func pathWithin(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
