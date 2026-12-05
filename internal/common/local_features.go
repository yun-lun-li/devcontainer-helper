package common

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type jsonProperty struct {
	name                   string
	start, valueStart, end int
}

func jsonProperties(data []byte) ([]jsonProperty, []byte, error) {
	clean, err := jsoncToJSON(data)
	if err != nil {
		return nil, nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(clean))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return nil, nil, fmt.Errorf("expected a JSON object")
	}
	var properties []jsonProperty
	for decoder.More() {
		before := int(decoder.InputOffset())
		key, err := decoder.Token()
		if err != nil {
			return nil, nil, err
		}
		start := before + bytes.IndexByte(clean[before:int(decoder.InputOffset())], '"')
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, nil, err
		}
		end := int(decoder.InputOffset())
		properties = append(properties, jsonProperty{key.(string), start, end - len(value), end})
	}
	if _, err := decoder.Token(); err != nil {
		return nil, nil, err
	}
	if !json.Valid(clean) {
		return nil, nil, fmt.Errorf("invalid JSON object")
	}
	return properties, clean, nil
}

// editJSONProperty updates, inserts, or removes a single object property while retaining comments.
func editJSONProperty(data []byte, key string, value []byte) ([]byte, error) {
	properties, clean, err := jsonProperties(data)
	if err != nil {
		return nil, err
	}
	for _, property := range properties {
		if property.name != key {
			continue
		}
		if value != nil {
			return spliceJSON(data, property.valueStart, property.end, value), nil
		}
		return removeJSONProperty(data, clean, property), nil
	}
	if value == nil {
		return data, nil
	}
	encodedKey, err := encodeJSONValue(key)
	if err != nil {
		return nil, err
	}
	insert := append(append(encodedKey, ':', ' '), value...)
	if len(properties) > 0 {
		insert = append(insert, ',')
	}
	insert = append([]byte("\n"), insert...)
	insert = append(insert, '\n')
	start := bytes.IndexByte(clean, '{') + 1
	return spliceJSON(data, start, start, insert), nil
}

func encodeJSONValue(value any) ([]byte, error) {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(out.Bytes(), []byte("\n")), nil
}

func jsonLineIndent(data []byte, offset int) string {
	start := bytes.LastIndexByte(data[:offset], '\n') + 1
	line := string(data[start:offset])
	return line[:len(line)-len(strings.TrimLeft(line, " \t"))]
}

func jsonIndentUnit(data []byte, properties []jsonProperty) string {
	for _, property := range properties {
		if indent := jsonLineIndent(data, property.start); indent != "" {
			return indent
		}
	}
	return "  "
}

var followingComma = regexp.MustCompile(`(?s)^(?:\s|//[^\r\n]*|/\*.*?\*/)*,`)

func removeJSONProperty(data, clean []byte, property jsonProperty) []byte {
	// Find the comma in the original suffix, including JSONC trailing commas.
	if match := followingComma.FindIndex(data[property.end:]); match != nil {
		comma := property.end + match[1] - 1
		data = spliceJSON(data, comma, comma+1, nil)
		return spliceJSON(data, property.start, property.end, nil)
	}
	data = spliceJSON(data, property.start, property.end, nil)
	previous := property.start - 1
	for previous >= 0 && bytes.ContainsRune([]byte(" \t\r\n"), rune(clean[previous])) {
		previous--
	}
	if previous >= 0 && clean[previous] == ',' {
		data = spliceJSON(data, previous, previous+1, nil)
	}
	return data
}

func spliceJSON(data []byte, start, end int, value []byte) []byte {
	result := append([]byte{}, data[:start]...)
	result = append(result, value...)
	return append(result, data[end:]...)
}

// SetLocalFeature updates one local Feature without changing other settings.
// A nil options value removes the Feature from the local configuration.
func SetLocalFeature(project, feature string, options map[string]any) error {
	base, err := readJSONCObject(filepath.Join(project, ".devcontainer", "devcontainer.json"))
	if err != nil {
		return err
	}
	if features, ok := base["features"].(map[string]any); ok && features[feature] != nil {
		return fmt.Errorf("Feature is configured in devcontainer.json; manage it there instead")
	}
	path := filepath.Join(project, ".devcontainer", "devcontainer.local.json")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		data, err = []byte("{}\n"), nil
	}
	if err != nil {
		return err
	}
	updated, err := editLocalFeature(data, feature, options)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return writeLocalConfig(path, updated)
}

// EnsureLocalContainerName adds "--name <name>" to runArgs in devcontainer.local.json
// when neither devcontainer.json nor devcontainer.local.json already sets --name.
func EnsureLocalContainerName(project, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil
	}
	merged, err := MergedDevcontainerConfig(project)
	if err != nil {
		return err
	}
	var mergedCfg struct {
		RunArgs []string `json:"runArgs"`
	}
	if err := json.Unmarshal(merged, &mergedCfg); err != nil {
		return fmt.Errorf("decode merged devcontainer runArgs: %w", err)
	}
	for _, arg := range mergedCfg.RunArgs {
		if arg == "--name" || strings.HasPrefix(arg, "--name=") {
			return nil
		}
	}

	path := filepath.Join(project, ".devcontainer", "devcontainer.local.json")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		data, err = []byte("{}\n"), nil
	}
	if err != nil {
		return err
	}
	updated, err := editLocalRunArgsContainerName(data, name)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return writeLocalConfig(path, updated)
}

func editLocalRunArgsContainerName(data []byte, name string) ([]byte, error) {
	properties, clean, err := jsonProperties(data)
	if err != nil {
		return nil, err
	}
	indent := jsonIndentUnit(data, properties)
	var runArgs []any
	for _, property := range properties {
		if property.name != "runArgs" {
			continue
		}
		if err := json.Unmarshal(clean[property.valueStart:property.end], &runArgs); err != nil {
			return nil, fmt.Errorf("runArgs: %w", err)
		}
		break
	}
	runArgs = append(runArgs, "--name", name)
	encoded, err := encodeJSONValue(runArgs)
	if err != nil {
		return nil, err
	}
	updated, err := editJSONProperty(data, "runArgs", encoded)
	if err != nil {
		return nil, err
	}
	return formatJSONC(updated, indent)
}

func editLocalFeature(data []byte, feature string, options map[string]any) ([]byte, error) {
	properties, _, err := jsonProperties(data)
	if err != nil {
		return nil, err
	}
	indent := jsonIndentUnit(data, properties)
	var features []byte
	hasFeatures := false
	for _, property := range properties {
		if property.name == "features" {
			features = data[property.valueStart:property.end]
			hasFeatures = true
			break
		}
	}
	if !hasFeatures {
		if options == nil {
			return formatJSONC(data, indent)
		}
		features = []byte("{}")
	}
	var value []byte
	if options != nil {
		value, err = encodeJSONValue(options)
		if err != nil {
			return nil, err
		}
	}
	features, err = editJSONProperty(features, feature, value)
	if err != nil {
		return nil, fmt.Errorf("features: %w", err)
	}
	updated, err := editJSONProperty(data, "features", features)
	if err != nil {
		return nil, err
	}
	return formatJSONC(updated, indent)
}

type jsoncTokenKind int

const (
	tokPunct jsoncTokenKind = iota
	tokValue
	tokLineComment
	tokBlockComment
)

type jsoncToken struct {
	kind           jsoncTokenKind
	text           string
	newlinesBefore int
}

func isJSONCComment(kind jsoncTokenKind) bool {
	return kind == tokLineComment || kind == tokBlockComment
}

func tokenizeJSONC(data []byte) ([]jsoncToken, error) {
	var tokens []jsoncToken
	for i := 0; i < len(data); {
		newlines := 0
		for i < len(data) {
			switch data[i] {
			case ' ', '\t', '\r':
				i++
			case '\n':
				newlines++
				i++
			default:
				goto nextToken
			}
		}
		break

	nextToken:
		c := data[i]
		switch {
		case c == '/' && i+1 < len(data) && data[i+1] == '/':
			start := i
			i += 2
			for i < len(data) && data[i] != '\n' && data[i] != '\r' {
				i++
			}
			tokens = append(tokens, jsoncToken{tokLineComment, string(data[start:i]), newlines})
		case c == '/' && i+1 < len(data) && data[i+1] == '*':
			start := i
			i += 2
			closed := false
			for i+1 < len(data) {
				if data[i] == '*' && data[i+1] == '/' {
					i += 2
					closed = true
					break
				}
				i++
			}
			if !closed {
				return nil, fmt.Errorf("unterminated block comment at offset %d", start)
			}
			tokens = append(tokens, jsoncToken{tokBlockComment, string(data[start:i]), newlines})
		case c == '{' || c == '}' || c == '[' || c == ']' || c == ':' || c == ',':
			tokens = append(tokens, jsoncToken{tokPunct, string(c), newlines})
			i++
		case c == '"':
			start := i
			i++
			escaped := false
			closed := false
			for i < len(data) {
				if escaped {
					escaped = false
				} else if data[i] == '\\' {
					escaped = true
				} else if data[i] == '"' {
					i++
					closed = true
					break
				}
				i++
			}
			if !closed {
				return nil, fmt.Errorf("unterminated string at offset %d", start)
			}
			tokens = append(tokens, jsoncToken{tokValue, string(data[start:i]), newlines})
		default:
			start := i
			for i < len(data) {
				b := data[i]
				if b == ' ' || b == '\t' || b == '\r' || b == '\n' ||
					b == '{' || b == '}' || b == '[' || b == ']' || b == ':' || b == ',' || b == '"' {
					break
				}
				if b == '/' && i+1 < len(data) && (data[i+1] == '/' || data[i+1] == '*') {
					break
				}
				i++
			}
			if i == start {
				return nil, fmt.Errorf("unexpected character %q at offset %d", c, i)
			}
			tokens = append(tokens, jsoncToken{tokValue, string(data[start:i]), newlines})
		}
	}
	return tokens, nil
}

// formatJSONC formats a valid JSONC document while preserving comments and key order.
func formatJSONC(data []byte, indent string) ([]byte, error) {
	clean, err := jsoncToJSON(data)
	if err != nil {
		return nil, err
	}
	if !json.Valid(clean) {
		return nil, fmt.Errorf("invalid JSON")
	}
	tokens, err := tokenizeJSONC(data)
	if err != nil {
		return nil, err
	}
	if indent == "" {
		indent = "  "
	}
	formatter := &jsoncFormatter{tokens: tokens, indent: indent}
	if err := formatter.formatDocument(); err != nil {
		return nil, err
	}
	return formatter.out.Bytes(), nil
}

type jsoncFormatter struct {
	tokens []jsoncToken
	pos    int
	indent string
	out    bytes.Buffer
}

func (f *jsoncFormatter) eof() bool         { return f.pos >= len(f.tokens) }
func (f *jsoncFormatter) peek() jsoncToken  { return f.tokens[f.pos] }
func (f *jsoncFormatter) next() jsoncToken  { tok := f.tokens[f.pos]; f.pos++; return tok }
func (f *jsoncFormatter) writeIndent(d int) { f.out.WriteString(strings.Repeat(f.indent, d)) }

func (f *jsoncFormatter) isTrailingComment(idx int) bool {
	if idx >= len(f.tokens) || !isJSONCComment(f.tokens[idx].kind) {
		return false
	}
	tok := f.tokens[idx]
	if tok.newlinesBefore > 0 {
		return false
	}
	if tok.kind == tokLineComment {
		return true
	}
	return idx+1 >= len(f.tokens) || f.tokens[idx+1].newlinesBefore > 0
}

func (f *jsoncFormatter) hasNextElement(closing string) bool {
	for i := f.pos; i < len(f.tokens); i++ {
		if isJSONCComment(f.tokens[i].kind) {
			continue
		}
		return !(f.tokens[i].kind == tokPunct && f.tokens[i].text == closing)
	}
	return false
}

func (f *jsoncFormatter) formatDocument() error {
	for !f.eof() && isJSONCComment(f.peek().kind) {
		f.out.WriteString(f.next().text)
		f.out.WriteByte('\n')
	}
	if err := f.formatValue(0); err != nil {
		return err
	}
	lineOpen := true
	for !f.eof() && isJSONCComment(f.peek().kind) {
		c := f.next()
		if lineOpen && c.newlinesBefore == 0 {
			f.out.WriteByte(' ')
			f.out.WriteString(c.text)
			if c.kind == tokLineComment {
				lineOpen = false
			}
		} else {
			f.out.WriteByte('\n')
			f.out.WriteString(c.text)
			lineOpen = c.kind != tokLineComment
		}
	}
	if !f.eof() {
		return fmt.Errorf("unexpected trailing token %q", f.peek().text)
	}
	f.out.WriteByte('\n')
	return nil
}

func (f *jsoncFormatter) formatValue(depth int) error {
	if f.eof() {
		return fmt.Errorf("unexpected end of JSON")
	}
	tok := f.peek()
	if tok.kind == tokPunct {
		switch tok.text {
		case "{":
			return f.formatContainer(depth, "{", "}", true)
		case "[":
			return f.formatContainer(depth, "[", "]", false)
		}
	}
	if tok.kind == tokValue {
		f.out.WriteString(f.next().text)
		return nil
	}
	return fmt.Errorf("unexpected token %q", tok.text)
}

func (f *jsoncFormatter) formatContainer(depth int, open, close string, isObject bool) error {
	f.next()
	f.out.WriteString(open)
	if !f.eof() && f.peek().kind == tokPunct && f.peek().text == close {
		f.next()
		f.out.WriteString(close)
		return nil
	}
	childDepth := depth + 1
	for {
		for !f.eof() && isJSONCComment(f.peek().kind) {
			f.out.WriteByte('\n')
			f.writeIndent(childDepth)
			f.out.WriteString(f.next().text)
		}
		if f.eof() {
			return fmt.Errorf("unterminated %s", open)
		}
		if f.peek().kind == tokPunct && f.peek().text == close {
			f.next()
			f.out.WriteByte('\n')
			f.writeIndent(depth)
			f.out.WriteString(close)
			return nil
		}
		f.out.WriteByte('\n')
		f.writeIndent(childDepth)
		if isObject {
			if err := f.formatProperty(childDepth); err != nil {
				return err
			}
		} else {
			if err := f.formatValue(childDepth); err != nil {
				return err
			}
		}
		var preComma []jsoncToken
		for !f.eof() && isJSONCComment(f.peek().kind) {
			preComma = append(preComma, f.next())
		}
		if !f.eof() && f.peek().kind == tokPunct && f.peek().text == "," {
			f.next()
		}
		if f.hasNextElement(close) {
			f.out.WriteByte(',')
		}
		lineOpen := true
		for _, c := range preComma {
			if lineOpen && c.newlinesBefore == 0 {
				f.out.WriteByte(' ')
				f.out.WriteString(c.text)
				if c.kind == tokLineComment {
					lineOpen = false
				}
			} else {
				f.out.WriteByte('\n')
				f.writeIndent(childDepth)
				f.out.WriteString(c.text)
				lineOpen = c.kind != tokLineComment
			}
		}
		for lineOpen && f.isTrailingComment(f.pos) {
			c := f.next()
			f.out.WriteByte(' ')
			f.out.WriteString(c.text)
			if c.kind == tokLineComment {
				lineOpen = false
			}
		}
	}
}

func (f *jsoncFormatter) formatProperty(depth int) error {
	if f.eof() || f.peek().kind != tokValue {
		return fmt.Errorf("expected property name")
	}
	f.out.WriteString(f.next().text)
	for !f.eof() && isJSONCComment(f.peek().kind) {
		c := f.next()
		f.out.WriteByte(' ')
		f.out.WriteString(c.text)
		if c.kind == tokLineComment {
			f.out.WriteByte('\n')
			f.writeIndent(depth)
		}
	}
	if f.eof() || f.peek().kind != tokPunct || f.peek().text != ":" {
		return fmt.Errorf("expected ':' after property name")
	}
	f.next()
	f.out.WriteByte(':')
	lineBroken := false
	for !f.eof() && isJSONCComment(f.peek().kind) {
		c := f.next()
		if lineBroken {
			f.out.WriteByte('\n')
			f.writeIndent(depth + 1)
		} else {
			f.out.WriteByte(' ')
		}
		f.out.WriteString(c.text)
		if c.kind == tokLineComment {
			lineBroken = true
		}
	}
	if lineBroken {
		f.out.WriteByte('\n')
		f.writeIndent(depth + 1)
	} else {
		f.out.WriteByte(' ')
	}
	return f.formatValue(depth)
}

func writeLocalConfig(path string, data []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".dch-local-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
