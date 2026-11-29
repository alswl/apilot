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

type taskSyntaxPredicate func(common.WorkbenchTask, common.WorkbenchConnection) bool

type workbenchTaskSyntax struct {
	match       taskSyntaxPredicate
	updatedDesc bool
}

type taskSyntaxParser struct {
	input       []rune
	pos         int
	updatedDesc bool
}

func parseWorkbenchTaskSyntax(input string) (workbenchTaskSyntax, error) {
	p := taskSyntaxParser{input: []rune(input)}
	p.skipSpace()
	if p.pos == len(p.input) {
		return workbenchTaskSyntax{}, nil
	}
	match, err := p.expression(0)
	if err == nil && p.pos < len(p.input) {
		err = p.problem(p.pos, "Unexpected token")
	}
	return workbenchTaskSyntax{match: match, updatedDesc: p.updatedDesc}, err
}

// Each alternative is a conjunction. Keeping alternatives and terms flat bounds
// evaluation depth by the nesting of parentheses, independent of query length.
func (p *taskSyntaxParser) expression(depth int) (taskSyntaxPredicate, error) {
	var alternatives [][]taskSyntaxPredicate
	var terms []taskSyntaxPredicate
	for {
		p.skipSpace()
		switch p.peek() {
		case 0, ')':
			if len(terms) == 0 && (depth != 0 || !p.updatedDesc || len(alternatives) != 0) {
				return nil, p.problem(p.pos, "Expected a predicate")
			}
			alternatives = append(alternatives, terms)
			return func(task common.WorkbenchTask, source common.WorkbenchConnection) bool {
				return slices.ContainsFunc(alternatives, func(terms []taskSyntaxPredicate) bool {
					return !slices.ContainsFunc(terms, func(term taskSyntaxPredicate) bool {
						return !term(task, source)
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
		default:
			start := p.pos
			word := p.word()
			if strings.EqualFold(word, "OR") {
				if len(terms) == 0 {
					return nil, p.problem(start, "Expected a predicate before OR")
				}
				alternatives = append(alternatives, terms)
				terms = nil
				continue
			}
			term, err := p.predicate(word, start, depth)
			if err != nil {
				return nil, err
			}
			if term != nil {
				terms = append(terms, term)
			}
		}
	}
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
			return func(task common.WorkbenchTask, _ common.WorkbenchConnection) bool {
				return isWorkbenchGitHubTask(task.Kind)
			}, nil
		}
	case "repo":
		if _, ok := integrations.GitHubRepositoryParts(value); ok {
			return func(task common.WorkbenchTask, source common.WorkbenchConnection) bool {
				return isWorkbenchGitHubTask(task.Kind) && strings.EqualFold(workbenchTaskRepository(task, source), value)
			}, nil
		}
	case "status":
		return func(task common.WorkbenchTask, _ common.WorkbenchConnection) bool {
			return strings.EqualFold(workbenchSyntaxStatus(task), value)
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
