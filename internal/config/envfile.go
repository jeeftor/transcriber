// Package config contains small environment-neutral configuration helpers.
package config

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"unicode"
)

// ReadEnvFile reads simple dotenv-style KEY=value assignments without
// changing the process environment. Missing files return an empty map so the
// same binary works with or without a .env file.
func ReadEnvFile(path string) (map[string]string, error) {
	values := make(map[string]string)
	if path == "" || strings.EqualFold(path, "none") {
		return values, nil
	}
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return values, nil
	}
	if err != nil {
		return nil, fmt.Errorf("open env file: %w", err)
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	lineNumber := 0
	for scanner.Scan() {
		lineNumber++
		key, value, ok, err := parseEnvLine(scanner.Text())
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, lineNumber, err)
		}
		if ok {
			values[key] = value
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read env file: %w", err)
	}
	return values, nil
}

// LoadEnvFile loads simple dotenv-style KEY=value assignments without
// overriding variables already present in the process environment. Missing
// files are ignored so the same binary works with or without a .env file.
func LoadEnvFile(path string) error {
	values, err := ReadEnvFile(path)
	if err != nil {
		return err
	}
	for key, value := range values {
		if _, exists := os.LookupEnv(key); exists {
			continue
		}
		if err := os.Setenv(key, value); err != nil {
			return fmt.Errorf("set %s: %w", key, err)
		}
	}
	return nil
}

func parseEnvLine(line string) (key, value string, ok bool, err error) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return "", "", false, nil
	}
	line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
	equals := strings.IndexByte(line, '=')
	if equals < 0 {
		return "", "", false, errors.New("expected KEY=value")
	}
	key = strings.TrimSpace(line[:equals])
	if !validEnvKey(key) {
		return "", "", false, fmt.Errorf("invalid environment key %q", key)
	}
	value = strings.TrimSpace(line[equals+1:])
	if len(value) >= 2 && value[0] == '\'' && value[len(value)-1] == '\'' {
		return key, value[1 : len(value)-1], true, nil
	}
	if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
		unquoted, err := strconv.Unquote(value)
		if err != nil {
			return "", "", false, fmt.Errorf("invalid quoted value for %s: %w", key, err)
		}
		return key, unquoted, true, nil
	}
	value = stripInlineComment(value)
	return key, strings.TrimSpace(value), true, nil
}

func validEnvKey(key string) bool {
	if key == "" {
		return false
	}
	for index, r := range key {
		if r == '_' || unicode.IsUpper(r) || unicode.IsLower(r) || index > 0 && unicode.IsDigit(r) {
			continue
		}
		return false
	}
	return true
}

func stripInlineComment(value string) string {
	for index, r := range value {
		if r != '#' {
			continue
		}
		if index == 0 || value[index-1] == ' ' || value[index-1] == '\t' {
			return value[:index]
		}
	}
	return value
}
