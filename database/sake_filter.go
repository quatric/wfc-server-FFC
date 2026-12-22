package database

import (
	"fmt"
	"strconv"
	"strings"
	"wwfc/filter"

	"github.com/jackc/pgconn"
)

// maxSakeFilterLen caps a client's filter text (SEC-181). Fossil Fighters: Champions' longest filter is about 130
// characters; without a cap one 1 MiB filter kept a core and a database connection busy for minutes.
const maxSakeFilterLen = 1024

type expression struct {
	ast   *filter.TreeNode
	query strings.Builder
	conn  *pgconn.PgConn
}

func createSqlFilter(conn *pgconn.PgConn, basenode *filter.TreeNode) (value string, err error) {
	defer func() {
		if r := recover(); r != nil {
			value = ""
			if e, ok := r.(error); ok {
				err = e
			} else {
				// Malformed or unsupported filter expression (a client error)
				err = fmt.Errorf("%w: %v", ErrSakeFilterUnsupported, r)
			}
		}
	}()

	e := &expression{ast: basenode, conn: conn}
	e.filterAppendRoot(basenode)
	return "(" + e.query.String() + ")", nil
}

func (e *expression) filterAppendRoot(basenode *filter.TreeNode) {
	for _, node := range basenode.Items() {
		switch node.Value.Category() {
		case filter.CatFunction:
			e.filterSwitchFunction(node)
			return

		case filter.CatValue:
			e.filterAppendNode(node)
			return

		case filter.CatOther:
			e.filterSwitchOther(node)
			return
		}
	}
	panic("eval failed")
}

func (e *expression) filterSwitchOther(node *filter.TreeNode) {
	switch v1 := node.Value.(type) {
	case *filter.GroupToken:
		if v1.GroupType == "()" {
			e.filterAppendRoot(node)
			return
		}
	}
	panic("invalid node " + node.String())
}

func (e *expression) filterSwitchFunction(node *filter.TreeNode) {
	switch v := node.Value.(type) {
	case *filter.OperatorToken:
		e.filterSwitchOperator(node, v)
	case *filter.FuncToken:
		switch strings.ToLower(v.Name) {
		case "substring":
			e.filterAppendFuncSubstring(v)
		default:
			panic("function not supported: " + v.Name)
		}
	default:
		panic("unexpected function type: " + node.String())
	}
}

func (e *expression) filterSwitchOperator(node *filter.TreeNode, val1 *filter.OperatorToken) {
	switch strings.ToLower(val1.Operator) {
	case "=", "!=":
		e.filterAppendOperator(strings.ToLower(val1.Operator), node.Items())

	case ">", "<", ">=", "<=", "+", "-", "&", "|", "^", "<<", ">>":
		e.filterAppendMathOperator(strings.ToLower(val1.Operator), node.Items())

	case "and":
		e.filterAppendAnd(node.Items())
	case "or":
		e.filterAppendOr(node.Items())

	default:
		panic("operator not supported: " + val1.Operator)
	}
}

func (e *expression) filterAppendNode(node *filter.TreeNode) {
	switch v := node.Value.(type) {
	case *filter.NumberToken:
		e.query.WriteString("'" + strconv.FormatInt(v.Value, 10) + "'")
	case *filter.IdentityToken:
		e.filterAppendQueryValue(v)
	case *filter.OperatorToken, *filter.FuncToken:
		e.filterSwitchFunction(node)
	case *filter.GroupToken:
		if v.GroupType == "()" {
			e.query.WriteString("(")
			e.filterAppendRoot(node)
			e.query.WriteString(")")
			return
		}
		panic("unexpected grouping type '" + v.GroupType + "': " + node.String())
	case *filter.TextToken:
		e.query.WriteString("(" + e.filterPushArg(v.Text) + ")::varchar")

	default:
		panic("unexpected value: " + node.String())
	}
}

func (e *expression) filterAppendAnd(args []*filter.TreeNode) {
	cnt := len(args)
	if cnt < 2 {
		panic("operator missing arguments")
	}

	e.query.WriteString("( ")
	e.filterAppendNode(args[0])
	e.query.WriteString(" AND ")
	e.filterAppendNode(args[1])
	e.query.WriteString(" )")
}

func (e *expression) filterAppendOr(args []*filter.TreeNode) {
	cnt := len(args)
	if cnt < 2 {
		panic("operator missing arguments")
	}

	e.query.WriteString("( ")
	e.filterAppendNode(args[0])
	e.query.WriteString(" OR ")
	e.filterAppendNode(args[1])
	e.query.WriteString(" )")
}

func (e *expression) filterAppendOperator(operator string, args []*filter.TreeNode) {
	cnt := len(args)
	if cnt != 2 {
		panic("operator requires exactly 2 arguments")
	}
	e.query.WriteString("( ")
	e.filterAppendNode(args[0])
	e.query.WriteString(" " + operator + " ")
	e.filterAppendNode(args[1])
	e.query.WriteString(" )")
}

func (e *expression) filterAppendMathOperator(operator string, args []*filter.TreeNode) {
	cnt := len(args)
	if cnt != 2 {
		panic("operator requires exactly 2 arguments")
	}
	// average_rating is a fractional value: compare it as numeric (the filter language only has
	// integer literals), everything else keeps upstream's bigint comparison
	cast := "bigint"
	if isAverageRating(args[0]) || isAverageRating(args[1]) {
		cast = "numeric"
	}
	e.query.WriteString("( (")
	e.filterAppendNode(args[0])
	e.query.WriteString(")::" + cast + " " + operator + " (")
	e.filterAppendNode(args[1])
	e.query.WriteString(")::" + cast + " )")
}

func (e *expression) filterAppendFuncSubstring(token *filter.FuncToken) {
	if len(token.Arguments) != 3 {
		panic("substring requires exactly 3 arguments")
	}

	e.query.WriteString("SUBSTRING( ")
	e.filterAppendRoot(token.Arguments[0])
	e.query.WriteString(", (")
	e.filterAppendRoot(token.Arguments[1])
	e.query.WriteString(")::bigint, (")
	e.filterAppendRoot(token.Arguments[2])
	e.query.WriteString(")::bigint )")
}

// Get a value from the record
func (e *expression) filterAppendQueryValue(token *filter.IdentityToken) {
	if token.Name == "ownerid" {
		e.query.WriteString("(owner_id)")
		return
	}
	if token.Name == "recordid" {
		e.query.WriteString("(record_id)")
		return
	}
	if token.Name == "gameid" {
		e.query.WriteString("(game_id)")
		return
	}
	if token.Name == "tableid" {
		e.query.WriteString("(table_id)")
		return
	}

	// Virtual rating fields are computed from sake_ratings, never from the stored JSON
	// (RateableYes tables store stale num_ratings/average_rating defaults there).
	const ratingsFrom = "FROM sake_ratings sr WHERE sr.game_id = sake_records.game_id AND sr.table_id = sake_records.table_id AND sr.record_id = sake_records.record_id"
	switch token.Name {
	case "num_ratings":
		e.query.WriteString("(SELECT COUNT(*) " + ratingsFrom + ")")
		return
	case "sum_ratings":
		e.query.WriteString("(SELECT COALESCE(SUM(sr.rating), 0) " + ratingsFrom + ")")
		return
	case "average_rating":
		e.query.WriteString("(SELECT COALESCE(AVG(sr.rating), 0)::numeric " + ratingsFrom + ")")
		return
	case "update_time", "my_rating":
		// update_time has no filter representation here and my_rating depends on the requesting
		// profile: both are rejected (sorting and reading them is supported).
		panic(ErrSakeFilterUnsupported)
	}

	e.query.WriteString("COALESCE(fields->" + e.filterPushArg(token.Name) + "->>'value', '0')")
}

func (e *expression) filterPushArg(arg string) string {
	// This is scary!!!
	if e.conn == nil {
		return `'` + strings.ReplaceAll(arg, "'", "''") + `'`
	}

	str, err := e.conn.EscapeString(arg)
	if err != nil {
		panic(err)
	}
	return `'` + str + `'`
}

func isAverageRating(node *filter.TreeNode) bool {
	v, ok := node.Value.(*filter.IdentityToken)
	return ok && v.Name == "average_rating"
}
