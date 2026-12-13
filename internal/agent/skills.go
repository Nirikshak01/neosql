package agent

import (
	"embed"
	"strings"
)

//go:embed skills/*.md
var skillsFS embed.FS

func readSkill(name string) string {
	b, err := skillsFS.ReadFile("skills/" + name)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// LoadDialectSkills returns core.md plus ONLY the skill file matching the connected database.
func LoadDialectSkills(engine string, isCSV bool) string {
	parts := []string{readSkill("core.md")}
	var dialectFile string
	if isCSV {
		dialectFile = "csv.md"
	} else {
		switch strings.ToLower(strings.TrimSpace(engine)) {
		case "sqlite":
			dialectFile = "sqlite.md"
		case "postgres", "postgresql":
			dialectFile = "postgres.md"
		case "mysql":
			dialectFile = "mysql.md"
		case "mongo", "mongodb":
			dialectFile = "mongodb.md"
		}
	}
	if dialectFile != "" {
		if d := readSkill(dialectFile); d != "" {
			parts = append(parts, d)
		}
	}
	return strings.Join(parts, "\n\n")
}
