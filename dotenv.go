package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"
)

func loadDotEnv(path string) error {
	file, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("open %s: %w", path, err)
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	for lineNum := 1; scanner.Scan(); lineNum++ {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "export ") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return fmt.Errorf("parse %s:%d: missing '='", path, lineNum)
		}
		key = strings.TrimSpace(key)
		if key == "" {
			return fmt.Errorf("parse %s:%d: empty key", path, lineNum)
		}
		value = strings.TrimSpace(value)
		unquoted, err := parseDotEnvValue(value)
		if err != nil {
			return fmt.Errorf("parse %s:%d: %w", path, lineNum, err)
		}
		if _, exists := os.LookupEnv(key); exists {
			continue
		}
		if err := os.Setenv(key, unquoted); err != nil {
			return fmt.Errorf("set %s from %s:%d: %w", key, path, lineNum, err)
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("scan %s: %w", path, err)
	}
	return nil
}

func parseDotEnvValue(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	if len(raw) >= 2 {
		if raw[0] == '\'' && raw[len(raw)-1] == '\'' {
			return raw[1 : len(raw)-1], nil
		}
		if raw[0] == '"' && raw[len(raw)-1] == '"' {
			replacer := strings.NewReplacer(
				`\\n`, "\n",
				`\\r`, "\r",
				`\\t`, "\t",
				`\\"`, `"`,
				`\\\\`, `\\`,
			)
			return replacer.Replace(raw[1 : len(raw)-1]), nil
		}
	}
	if strings.HasPrefix(raw, `"`) || strings.HasPrefix(raw, `'`) {
		return "", fmt.Errorf("unterminated quoted value")
	}
	if idx := strings.Index(raw, " #"); idx >= 0 {
		raw = strings.TrimSpace(raw[:idx])
	}
	return raw, nil
}
