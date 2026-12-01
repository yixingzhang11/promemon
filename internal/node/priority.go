package node

import (
	"encoding/json"
	"os"
	"regexp"
)

type priorityRule struct {
	Pattern    string
	Multiplier int
	re         *regexp.Regexp
}

func loadPriorityConfig(path string) []priorityRule {
	if path == "" {
		return nil
	}
	data, _ := os.ReadFile(path)
	var rules []priorityRule
	json.Unmarshal(data, &rules)
	for i := range rules {
		rules[i].re = regexp.MustCompile(rules[i].Pattern)
	}
	return rules
}

func multiplierFor(rules []priorityRule, name string) int {
	for _, r := range rules {
		if r.re.MatchString(name) {
			return r.Multiplier
		}
	}
	return 5
}
