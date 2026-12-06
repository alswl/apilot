package services

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/integrations"
)

type taskSyntaxPredicate func(workbenchPreparedRow) bool

type workbenchTaskSyntax struct {
	predicate   taskSyntaxPredicate
	updatedDesc bool
}

func (syntax workbenchTaskSyntax) match(task common.WorkbenchTask, source common.WorkbenchConnection) bool {
	return syntax.predicate == nil || syntax.predicate(workbenchPreparedRow{task: queryTask{item: common.WorkbenchQueryItem{Task: task}}, source: source})
}

func (syntax workbenchTaskSyntax) matchRow(row workbenchPreparedRow) bool {
	return syntax.predicate == nil || syntax.predicate(row)
}

type taskSyntaxParser struct {
	input       []rune
	pos         int
	list        bool
	updatedDesc bool
}

func parseWorkbenchTaskSyntax(input string) (workbenchTaskSyntax, error) {
	return parseTaskSyntax(input, false)
}

func parseTaskSyntax(input string, list bool) (workbenchTaskSyntax, error) {
	p := taskSyntaxParser{input: []rune(input), list: list}
	p.skipSpace()
	if p.pos == len(p.input) {
		return workbenchTaskSyntax{}, nil
	}
	match, err := p.expression(0)
	if err == nil && p.pos < len(p.input) {
		err = p.problem(p.pos, "Unexpected token")
	}
	return workbenchTaskSyntax{predicate: match, updatedDesc: p.updatedDesc}, err
}

// Each alternative is a conjunction. Keeping alternatives and terms flat bounds
// evaluation depth by the nesting of parentheses, independent of query length.
func (p *taskSyntaxParser) expression(depth int) (taskSyntaxPredicate, error) {
	var alternatives [][]taskSyntaxPredicate
	var terms []taskSyntaxPredicate
	afterAnd := false
	for {
		p.skipSpace()
		switch p.peek() {
		case 0, ')':
			if afterAnd {
				return nil, p.problem(p.pos, "Expected a predicate after AND")
			}
			if len(terms) == 0 && (depth != 0 || !p.updatedDesc || len(alternatives) != 0) {
				return nil, p.problem(p.pos, "Expected a predicate")
			}
			alternatives = append(alternatives, terms)
			return func(row workbenchPreparedRow) bool {
				return slices.ContainsFunc(alternatives, func(terms []taskSyntaxPredicate) bool {
					return !slices.ContainsFunc(terms, func(term taskSyntaxPredicate) bool {
						return !term(row)
					})
				})
			}, nil
		case '(':
			if depth == 64 {
				return nil, p.problem(p.pos, "Too many nested groups")
			}
			p.pos++
			group, err := p.expression(depth + 1)
			if err != nil {
				return nil, err
			}
			if p.peek() != ')' {
				return nil, p.problem(p.pos, "Expected closing parenthesis")
			}
			p.pos++
			terms = append(terms, group)
			afterAnd = false
		default:
			start := p.pos
			word := p.word()
			if strings.EqualFold(word, "OR") {
				if afterAnd {
					return nil, p.problem(start, "Expected a predicate after AND")
				}
				if len(terms) == 0 {
					return nil, p.problem(start, "Expected a predicate before OR")
				}
				alternatives = append(alternatives, terms)
				terms = nil
				continue
			}
			if p.list && strings.EqualFold(word, "AND") {
				if len(terms) == 0 || afterAnd {
					return nil, p.problem(start, "Expected a predicate before AND")
				}
				afterAnd = true
				continue
			}
			term, err := p.term(word, start, depth)
			if err != nil {
				return nil, err
			}
			if term != nil {
				terms = append(terms, term)
				afterAnd = false
			}
		}
	}
}

func (p *taskSyntaxParser) term(word string, start, depth int) (taskSyntaxPredicate, error) {
	if !p.list || listSyntaxQualifier(word) {
		return p.predicate(word, start, depth)
	}
	var keyword string
	if word == "" {
		value, err := p.quoted()
		if err != nil {
			return nil, err
		}
		if !taskSyntaxDelimiter(p.peek()) {
			return nil, p.problem(p.pos, "Expected a separator after quoted value")
		}
		keyword = value
	} else {
		// A run of unqualified words keeps the legacy literal substring semantics.
		end := p.pos
		for {
			p.skipSpace()
			next := p.word()
			if next == "" || strings.EqualFold(next, "OR") || strings.EqualFold(next, "AND") || listSyntaxQualifier(next) {
				p.pos = end
				break
			}
			end = p.pos
		}
		if p.peek() == '"' {
			return nil, p.problem(p.pos, "Expected a separator before quoted value")
		}
		keyword = string(p.input[start:end])
	}
	keyword = strings.ToLower(strings.TrimSpace(keyword))
	if keyword == "" {
		return nil, p.problem(start, "Expected literal search text")
	}
	return func(row workbenchPreparedRow) bool {
		return workbenchQueryKeyword(keyword, row.task, row.source, row.connector)
	}, nil
}

// List lookahead identifies qualifier keys without consuming quoted values or setting sort.
func listSyntaxQualifier(word string) bool {
	key, _, found := strings.Cut(word, ":")
	if !found {
		return false
	}
	switch key {
	case "is", "repo", "status", "sort":
		return true
	}
	return false
}

func (p *taskSyntaxParser) predicate(word string, start, depth int) (taskSyntaxPredicate, error) {
	key, value, ok := strings.Cut(word, ":")
	if !ok {
		return nil, p.problem(start, "Expected a field:value predicate")
	}
	valueStart := start + len([]rune(key)) + 1
	if value == "" && p.peek() == '"' {
		var err error
		value, err = p.quoted()
		if err != nil {
			return nil, err
		}
		if !taskSyntaxDelimiter(p.peek()) {
			return nil, p.problem(p.pos, "Expected a separator after quoted value")
		}
	}
	if strings.TrimSpace(value) == "" {
		return nil, p.problem(valueStart, "Expected a predicate value")
	}
	switch key {
	case "is":
		if value == "issue" {
			return func(row workbenchPreparedRow) bool {
				return isWorkbenchGitHubTask(row.task.item.Task.Kind)
			}, nil
		}
	case "repo":
		if _, ok := integrations.GitHubRepositoryParts(value); ok {
			return func(row workbenchPreparedRow) bool {
				task := row.task.item.Task
				return isWorkbenchGitHubTask(task.Kind) && strings.EqualFold(workbenchTaskRepository(task, row.source), value)
			}, nil
		}
	case "status":
		return func(row workbenchPreparedRow) bool {
			return strings.EqualFold(workbenchSyntaxStatus(row.task.item.Task), value)
		}, nil
	case "sort":
		if value == "updated-desc" && depth == 0 && !p.updatedDesc {
			p.updatedDesc = true
			return nil, nil
		}
	default:
		return nil, p.problem(start, "Unknown query field")
	}
	return nil, p.problem(valueStart, "Invalid "+key+" predicate")
}

func (p *taskSyntaxParser) quoted() (string, error) {
	start := p.pos
	p.pos++
	for p.pos < len(p.input) {
		r := p.peek()
		p.pos++
		switch r {
		case '\\':
			if p.pos < len(p.input) {
				p.pos++
			}
		case '"':
			value, err := strconv.Unquote(string(p.input[start:p.pos]))
			if err != nil {
				return "", p.problem(start, "Invalid quoted value")
			}
			return value, nil
		}
	}
	return "", p.problem(p.pos, "Unterminated quoted value")
}

func (p *taskSyntaxParser) peek() rune {
	if p.pos == len(p.input) {
		return 0
	}
	return p.input[p.pos]
}

func (p *taskSyntaxParser) skipSpace() {
	for unicode.IsSpace(p.peek()) {
		p.pos++
	}
}

func (p *taskSyntaxParser) word() string {
	start := p.pos
	for !taskSyntaxDelimiter(p.peek()) {
		p.pos++
	}
	return string(p.input[start:p.pos])
}

func taskSyntaxDelimiter(r rune) bool {
	return r == 0 || r == '(' || r == ')' || r == '"' || unicode.IsSpace(r)
}

func (p *taskSyntaxParser) problem(pos int, message string) error {
	line, column := 1, 1
	for _, r := range p.input[:pos] {
		if r == '\n' {
			line, column = line+1, 1
		} else {
			column++
		}
	}
	err := common.Err("INVALID_ARGUMENT", fmt.Sprintf("%s at line %d, column %d", message, line, column))
	err.Details["line"], err.Details["column"] = line, column
	return err
}

func workbenchSyntaxStatus(task common.WorkbenchTask) string {
	if isWorkbenchGitHubTask(task.Kind) {
		var status string
		for _, label := range task.Labels {
			suffix, ok := strings.CutPrefix(label, "status:")
			value := strings.TrimSpace(suffix)
			if !ok || value == "" {
				continue
			}
			if status != "" && !strings.EqualFold(status, value) {
				return ""
			}
			status = value
		}
		if status != "" {
			return status
		}
	}
	switch task.State {
	case "open":
		return "Open"
	case "in_progress":
		return "In progress"
	case "done":
		return "Done"
	case "cancelled":
		return "Cancelled"
	default:
		return "Unknown"
	}
}
