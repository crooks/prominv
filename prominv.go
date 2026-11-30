package main

import (
	"context"
	"encoding/json"
	"fmt"
	"gitlab/prominv/children"
	"gitlab/prominv/config"
	"log"
	"os"
	"strings"
	"time"

	"github.com/prometheus/client_golang/api"
	v1 "github.com/prometheus/client_golang/api/prometheus/v1"
	"github.com/prometheus/common/model"
)

const queryTimeout = 10 * time.Second

// reservedLabels maps Prometheus label names that clash with reserved Ansible
// variable names to a safe replacement. This list is far from exhaustive!
var reservedLabels = map[model.LabelName]model.LabelName{
	"notify":      "notify_team",
	"environment": "env",
}

// queryVector runs an instant PromQL query and returns the resulting vector.
func queryVector(ctx context.Context, url, query string) (model.Vector, error) {
	client, err := api.NewClient(api.Config{Address: url})
	if err != nil {
		return nil, fmt.Errorf("creating client: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()

	result, warnings, err := v1.NewAPI(client).Query(ctx, query, time.Now())
	if err != nil {
		return nil, fmt.Errorf("querying Prometheus at %s: %w", url, err)
	}
	if len(warnings) > 0 {
		// stdout is consumed by Ansible as JSON, so warnings must go to stderr.
		log.Printf("Warnings: %v", warnings)
	}

	vector, ok := result.(model.Vector)
	if !ok {
		return nil, fmt.Errorf("expected a vector result, got %s", result.Type())
	}
	return vector, nil
}

// sanitise lowercases s and replaces hyphens, which are invalid in Ansible group names.
func sanitise(s string) string {
	return strings.ReplaceAll(strings.ToLower(s), "-", "_")
}

// groupName builds an Ansible group name in the format <label>_<value>.
func groupName(label, value string) string {
	return sanitise(label) + "_" + sanitise(value)
}

// renameReservedLabels renames any labels that clash with reserved Ansible variables, in place.
func renameReservedLabels(labels model.Metric) {
	for from, to := range reservedLabels {
		if v, ok := labels[from]; ok {
			labels[to] = v
			delete(labels, from)
		}
	}
}

// buildInventory converts a Prometheus vector into an Ansible dynamic inventory.
func buildInventory(cfg *config.Config, vector model.Vector) (map[string]any, error) {
	groups := children.NewChildren()
	hostvars := make(map[string]model.Metric)

	// isBoolValue stays true until a metric value other than 0 or 1 is seen.
	isBoolValue := true

	for _, sample := range vector {
		labels := sample.Metric
		inst, ok := labels["instance"]
		if !ok {
			continue
		}
		instance := string(inst)

		renameReservedLabels(labels)

		// Every instance belongs to the "all" group.
		groups.AddMember("all", instance)

		// Populate a group for each configured GroupBy label present on the sample.
		for _, label := range cfg.Labels.GroupBy {
			if value, ok := labels[model.LabelName(label)]; ok {
				groups.AddMember(groupName(label, string(value)), instance)
			}
		}

		// While every value so far is 0 or 1, populate the "bool0"/"bool1" groups.
		// On the first non-boolean value, drop both groups for good.
		if isBoolValue {
			switch sample.Value {
			case 0:
				groups.AddMember("bool0", instance)
			case 1:
				groups.AddMember("bool1", instance)
			default:
				groups.DelChild("bool0")
				groups.DelChild("bool1")
				isBoolValue = false
			}
		}

		// Strip labels we don't want exposed as hostvars.
		for _, l := range cfg.Labels.Delete {
			delete(labels, model.LabelName(l))
		}
		hostvars[instance] = labels
	}

	inventory := map[string]any{
		"_meta": map[string]any{"hostvars": hostvars},
	}

	for _, name := range groups.GetAllChildren(true) {
		members, err := groups.MemberSlice(name)
		if err != nil {
			return nil, fmt.Errorf("generating member slice for %q: %w", name, err)
		}
		group := map[string]any{"hosts": members}
		if name == "all" {
			// "all" must not be a child of itself, hence false.
			group["children"] = groups.GetAllChildren(false)
		}
		inventory[name] = group
	}
	if _, ok := inventory["all"]; !ok {
		inventory["all"] = map[string]any{"children": groups.GetAllChildren(false)}
	}

	return inventory, nil
}

func run() error {
	// The config file can only be set via a command line flag or an environment variable.
	cfg, err := config.ParseConfig(config.GetConfigFilename())
	if err != nil {
		return fmt.Errorf("cannot parse config: %w", err)
	}

	if !config.DoList() {
		fmt.Printf("%+v\n", cfg)
		return nil
	}

	vector, err := queryVector(context.Background(), cfg.URL, cfg.Query)
	if err != nil {
		return err
	}
	inventory, err := buildInventory(cfg, vector)
	if err != nil {
		return err
	}

	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(inventory)
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
