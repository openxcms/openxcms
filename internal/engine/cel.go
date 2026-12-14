package engine

import (
	"errors"
	"fmt"
	"time"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"

	"openxcms/internal/calendar"
)

// CEL environment 1 (docs/case-type-definitions.md): the variables case,
// input, actor, now, and today, and the functions codeList(name) and
// courtDays(from, to). Dates are "YYYY-MM-DD" strings, which compare in
// date order. Adding a variable or function makes a new environment
// version.
const CELEnvironment = 1

// costLimit bounds an expression's evaluation, so every rule terminates.
const costLimit = 100_000

func newEnv(d *Definition) (*cel.Env, error) {
	lists := map[string][]string{}
	for _, cl := range d.CodeLists {
		for _, v := range cl.Values {
			lists[cl.Code] = append(lists[cl.Code], v.Code)
		}
	}
	return cel.NewEnv(
		cel.Variable("case", cel.DynType),
		cel.Variable("input", cel.DynType),
		cel.Variable("actor", cel.DynType),
		cel.Variable("now", cel.TimestampType),
		cel.Variable("today", cel.StringType),
		cel.Function("codeList",
			cel.Overload("codeList_string", []*cel.Type{cel.StringType}, cel.ListType(cel.StringType),
				cel.UnaryBinding(func(name ref.Val) ref.Val {
					codes, ok := lists[string(name.(types.String))]
					if !ok {
						return types.NewErr("no code list %q", name)
					}
					return types.DefaultTypeAdapter.NativeToValue(codes)
				}))),
		// courtDays is declared here and bound per evaluation to the court's
		// calendar (see program).
		cel.Function("courtDays",
			cel.Overload("courtDays_string_string", []*cel.Type{cel.StringType, cel.StringType}, cel.IntType)),
	)
}

// compiled holds a definition's checked expressions.
type compiled struct {
	env   *cel.Env
	progs map[string]*cel.Ast // by expression text
}

func compile(d *Definition) (*compiled, Problems) {
	env, err := newEnv(d)
	if err != nil {
		return nil, Problems{"cel environment: " + err.Error()}
	}
	c := &compiled{env: env, progs: map[string]*cel.Ast{}}
	var ps Problems
	add := func(where, expr string, want *cel.Type) {
		if expr == "" {
			return
		}
		ast, iss := env.Compile(expr)
		if iss.Err() != nil {
			ps = append(ps, fmt.Sprintf("expression in %s: %v", where, iss.Err()))
			return
		}
		if want != nil && !ast.OutputType().IsExactType(want) && !ast.OutputType().IsExactType(cel.DynType) {
			ps = append(ps, fmt.Sprintf("expression in %s gives %s, not %s", where, ast.OutputType(), want))
			return
		}
		c.progs[expr] = ast
	}
	for _, f := range d.Fields {
		add("field "+f.Code+" validation", f.Validation, cel.BoolType)
	}
	for _, e := range d.Events {
		add("event "+e.Code+" guard", e.Guard, cel.BoolType)
		for _, ef := range e.Effects {
			add("event "+e.Code+" effect participant", ef.Participant, cel.StringType)
		}
	}
	for _, r := range d.Rules {
		add("rule "+r.Code+" condition", r.Condition, cel.BoolType)
		add("rule "+r.Code+" from", r.Result.From, nil)
	}
	return c, ps
}

// evalCtx is what one evaluation sees.
type evalCtx struct {
	vars     map[string]any
	calendar *calendar.Calendar
}

func (c *compiled) eval(expr string, ec evalCtx) (ref.Val, error) {
	ast, ok := c.progs[expr]
	if !ok {
		return nil, fmt.Errorf("expression not compiled: %s", expr)
	}
	cal := ec.calendar
	prg, err := c.env.Program(ast, cel.CostLimit(costLimit), cel.Functions(
		functionsOverload{id: "courtDays_string_string", binary: func(a, b ref.Val) ref.Val {
			if cal == nil {
				return types.NewErr("courtDays needs the court's calendar")
			}
			from, err1 := calendar.ParseDate(string(a.(types.String)))
			to, err2 := calendar.ParseDate(string(b.(types.String)))
			if err := errors.Join(err1, err2); err != nil {
				return types.NewErr("%v", err)
			}
			n, err := cal.CourtDays(from, to)
			if err != nil {
				return types.NewErr("%v", err)
			}
			return types.Int(n)
		}}.overload()))
	if err != nil {
		return nil, err
	}
	out, _, err := prg.Eval(ec.vars)
	return out, err
}

func (c *compiled) evalBool(expr string, ec evalCtx) (bool, error) {
	v, err := c.eval(expr, ec)
	if err != nil {
		return false, err
	}
	b, ok := v.(types.Bool)
	if !ok {
		return false, fmt.Errorf("%s gave %v, not true or false", expr, v)
	}
	return bool(b), nil
}

func (c *compiled) evalString(expr string, ec evalCtx) (string, error) {
	v, err := c.eval(expr, ec)
	if err != nil {
		return "", err
	}
	s, ok := v.(types.String)
	if !ok {
		return "", fmt.Errorf("%s gave %v, not text", expr, v)
	}
	return string(s), nil
}

func (c *compiled) evalDate(expr string, ec evalCtx) (calendar.Date, error) {
	v, err := c.eval(expr, ec)
	if err != nil {
		return calendar.Date{}, err
	}
	switch x := v.(type) {
	case types.String:
		return calendar.ParseDate(string(x))
	case types.Timestamp:
		if ec.calendar != nil {
			loc, err := ec.calendar.Location(calendar.DateOf(x.Time.UTC()))
			if err == nil {
				return calendar.In(x.Time, loc), nil
			}
		}
		return calendar.DateOf(x.Time.UTC()), nil
	}
	return calendar.Date{}, fmt.Errorf("%s gave %v, not a date", expr, v)
}

// vars builds the activation for an evaluation.
func vars(caseVal map[string]any, input map[string]any, actor map[string]any, now time.Time, today calendar.Date) map[string]any {
	v := map[string]any{"input": input, "actor": actor, "now": now, "today": today.String()}
	if caseVal != nil {
		v["case"] = caseVal
	} else {
		v["case"] = map[string]any{}
	}
	return v
}
