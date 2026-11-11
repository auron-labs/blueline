package projects

import "strconv"

// repairDuplicateIDs renames repeated node ids in a decoded pen.dev document,
// which tolerates them while native documents do not. In document order the
// first node keeps its id and each later one becomes "<id>-N", an id unused
// anywhere in the document, so local refs keep resolving to the first node.
// Keys of `descendants` maps are not rewritten: they may name either node.
// It returns the number of nodes renamed.
func repairDuplicateIDs(doc map[string]any) int {
	used := map[string]bool{}
	var collect func(any)
	collect = func(children any) {
		list, _ := children.([]any)
		for _, c := range list {
			if node, ok := c.(map[string]any); ok {
				if id, ok := node["id"].(string); ok {
					used[id] = true
				}
				collect(node["children"])
			}
		}
	}
	collect(doc["children"])

	seen := map[string]bool{}
	renamed := 0
	var walk func(any)
	walk = func(children any) {
		list, _ := children.([]any)
		for _, c := range list {
			node, ok := c.(map[string]any)
			if !ok {
				continue
			}
			if id, ok := node["id"].(string); ok {
				if seen[id] {
					fresh := id
					for n := 2; used[fresh]; n++ {
						fresh = id + "-" + strconv.Itoa(n)
					}
					used[fresh] = true
					node["id"] = fresh
					id = fresh
					renamed++
				}
				seen[id] = true
			}
			walk(node["children"])
		}
	}
	walk(doc["children"])
	return renamed
}
