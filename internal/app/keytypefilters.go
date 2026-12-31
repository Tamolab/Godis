package app

// keyTypeFilters are the values of the type select: "" stands for every
// type, the rest are Redis type names.
var keyTypeFilters = []string{"", "string", "hash", "list", "set", "zset", "stream"}

func keyTypeName(v string) string {
	switch v {
	case "string":
		return "String"
	case "hash":
		return "Hash"
	case "list":
		return "List"
	case "set":
		return "Set"
	case "zset":
		return "Sorted set"
	case "stream":
		return "Stream"
	}
	return "All types"
}
