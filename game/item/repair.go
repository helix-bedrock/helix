package item

import (
	"slices"
	"strings"

	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/itemcomponent"
	"github.com/helix-bedrock/helix/internal/nbtnum"
)

// What an entry of the repairable component restores, and how it names an item tag.
const (
	// RepairAmountOther restores the durability the other item has left.
	RepairAmountOther = "context.other->query.remaining_durability"
	// RepairAmountQuarter restores a quarter of the most durability.
	RepairAmountQuarter = "query.max_durability * 0.25"
	// repairTagPrefix and repairTagSuffix stand around the item tag a rule asks for.
	repairTagPrefix = "q.all_tags('"
	repairTagSuffix = "')"
)

// RepairRule is an entry of BDS's repairable component.
type RepairRule struct {
	// Names and Tags are the items it takes as repair material, by name and by item tag.
	Names, Tags []string
	// Amount is the expression for what one of them restores: RepairAmountOther or
	// RepairAmountQuarter.
	Amount string
}

// RepairRules are an item's rules, with its durability as the component holds it.
type RepairRules struct {
	// Rules are the entries, the first that takes an item decides.
	Rules []RepairRule
	// Max is the item's durability, 0 for none.
	Max int32
}

// LoadRepairRules reads the repairable component of each item that has one.
func LoadRepairRules() (map[string]*RepairRules, error) {
	entries, err := data.ItemRegistry()
	if err != nil {
		return nil, err
	}
	out := map[string]*RepairRules{}
	for _, it := range entries {
		r, ok := itemcomponent.Fields(it.Data, itemcomponent.Repairable)
		if !ok {
			continue
		}
		rules := &RepairRules{}
		if d, ok := itemcomponent.Fields(it.Data, itemcomponent.Durability); ok {
			rules.Max, _ = d[itemcomponent.MaxDurability].(int32)
		}
		for _, entry := range nbtnum.List(r[itemcomponent.RepairItems]) {
			m, _ := entry.(map[string]any)
			rule := RepairRule{}
			rule.Amount, _ = m[itemcomponent.RepairAmount].(string)
			for _, x := range nbtnum.List(m[itemcomponent.Items]) {
				d, _ := x.(map[string]any)
				if name, ok := d[itemcomponent.ItemName].(string); ok {
					rule.Names = append(rule.Names, name)
				}
				if tag, ok := d[itemcomponent.ItemTags].(string); ok {
					rule.Tags = append(rule.Tags, strings.TrimSuffix(strings.TrimPrefix(tag, repairTagPrefix), repairTagSuffix))
				}
			}
			rules.Rules = append(rules.Rules, rule)
		}
		out[it.Name] = rules
	}
	return out, nil
}

// For is the first rule that takes an item with a name and tags as repair material, nil for none.
func (r *RepairRules) For(name string, tags []string) *RepairRule {
	for i := range r.Rules {
		rule := &r.Rules[i]
		if slices.Contains(rule.Names, name) || slices.ContainsFunc(rule.Tags, func(t string) bool { return slices.Contains(tags, t) }) {
			return rule
		}
	}
	return nil
}
