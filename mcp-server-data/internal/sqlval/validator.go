package sqlval

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/pingcap/tidb/pkg/parser"
	"github.com/pingcap/tidb/pkg/parser/ast"
	_ "github.com/pingcap/tidb/pkg/parser/test_driver"
)

const errRejectMsg = "仅支持当前库的单条只读 SELECT，请检查语法、函数、注释及锁定子句"

var (
	unsafeTokenRe = regexp.MustCompile(`/\*|--|#|@|:=|\\|\x00`)
	limitSuffixRe = regexp.MustCompile(`(?i)\blimit\s+(?:(\d+)\s*,\s*)?(\d+)(\s+offset\s+\d+)?$`)
	identRe       = regexp.MustCompile(`^[A-Za-z0-9_$]+$`)
)

var allowedFunctions = func() map[string]struct{} {
	list := strings.Fields(`
		COUNT AVG SUM MIN MAX GROUP_CONCAT STDDEV STDDEV_POP STDDEV_SAMP VARIANCE VAR_POP VAR_SAMP
		JSON_ARRAYAGG JSON_OBJECTAGG
		ABS CEIL CEILING FLOOR ROUND MOD POWER POW SQRT TRUNCATE GREATEST LEAST SIGN
		IF IFNULL NULLIF COALESCE CAST CONVERT CONCAT CONCAT_WS LENGTH CHAR_LENGTH CHARACTER_LENGTH
		LOWER LCASE UPPER UCASE TRIM LTRIM RTRIM SUBSTRING SUBSTR LEFT RIGHT REPLACE LOCATE INSTR
		DATE TIME DATE_FORMAT DATE_ADD DATE_SUB TIMESTAMPDIFF TIMESTAMPADD DATEDIFF
		NOW CURDATE CURTIME CURRENT_DATE CURRENT_TIMESTAMP YEAR MONTH DAY DAYOFMONTH
		DAYOFWEEK DAYOFYEAR WEEK QUARTER HOUR MINUTE SECOND LAST_DAY FROM_UNIXTIME UNIX_TIMESTAMP
		STR_TO_DATE
		JSON_EXTRACT JSON_UNQUOTE JSON_LENGTH JSON_CONTAINS JSON_TYPE JSON_KEYS
		ROW_NUMBER RANK DENSE_RANK NTILE PERCENT_RANK CUME_DIST
		LAG LEAD FIRST_VALUE LAST_VALUE NTH_VALUE
		DATABASE VERSION
		APPROX_COUNT_DISTINCT BITMAP_COUNT HLL_CARDINALITY HLL_UNION_AGG
		DATE_TRUNC SPLIT ARRAY_LENGTH ARRAY_AGG ARRAY_DISTINCT
		JSON_QUERY GET_JSON_STRING GET_JSON_INT GET_JSON_DOUBLE PARSE_JSON
	`)
	m := make(map[string]struct{}, len(list))
	for _, fn := range list {
		m[strings.ToUpper(fn)] = struct{}{}
	}
	return m
}()

type astInspector struct {
	database string
	err      error
}

func (v *astInspector) reject() {
	if v.err == nil {
		v.err = errors.New(errRejectMsg)
	}
}

func (v *astInspector) Enter(n ast.Node) (ast.Node, bool) {
	if v.err != nil {
		return n, true
	}
	switch node := n.(type) {
	case *ast.SelectStmt:
		if node.LockInfo != nil || node.SelectIntoOpt != nil {
			v.reject()
			return n, true
		}
	case *ast.TableName:
		if node.Schema.L != "" && !strings.EqualFold(node.Schema.L, v.database) {
			v.reject()
			return n, true
		}
	case *ast.VariableExpr:
		v.reject()
		return n, true
	case *ast.FuncCallExpr:
		if node.Schema.L != "" {
			v.reject()
			return n, true
		}
		if _, ok := allowedFunctions[strings.ToUpper(node.FnName.L)]; !ok {
			v.reject()
			return n, true
		}
	case *ast.AggregateFuncExpr:
		if _, ok := allowedFunctions[strings.ToUpper(node.F)]; !ok {
			v.reject()
			return n, true
		}
	case *ast.WindowFuncExpr:
		if _, ok := allowedFunctions[strings.ToUpper(node.Name)]; !ok {
			v.reject()
			return n, true
		}
	}
	return n, false
}

func (v *astInspector) Leave(n ast.Node) (ast.Node, bool) {
	return n, v.err == nil
}

// ValidateReadOnly validates that input is a single read-only SELECT against database.
// When capLimit > 0 (1..1000), clamps or appends outer LIMIT to capLimit+1 for truncation detection.
// When capLimit == 0, returns the validated SQL without modifying LIMIT (used by EXPLAIN).
func ValidateReadOnly(input string, database string, capLimit int) (string, error) {
	sql := strings.TrimSpace(input)
	sql = strings.TrimRight(strings.TrimSuffix(sql, ";"), " \t\r\n")
	if sql == "" || len(sql) > 32768 || unsafeTokenRe.MatchString(sql) {
		return "", errors.New(errRejectMsg)
	}

	p := parser.New()
	stmts, _, err := p.Parse(sql, "", "")
	if err != nil || len(stmts) != 1 {
		return "", errors.New(errRejectMsg)
	}

	var hasOuterLimit bool
	switch stmt := stmts[0].(type) {
	case *ast.SelectStmt:
		hasOuterLimit = stmt.Limit != nil
	case *ast.SetOprStmt:
		hasOuterLimit = stmt.Limit != nil
	default:
		return "", errors.New(errRejectMsg)
	}

	insp := &astInspector{database: database}
	stmts[0].Accept(insp)
	if insp.err != nil {
		return "", insp.err
	}

	if capLimit == 0 {
		return sql, nil
	}
	if capLimit < 1 || capLimit > 1000 {
		return "", errors.New(errRejectMsg)
	}

	maxFetch := capLimit + 1
	if !hasOuterLimit {
		return fmt.Sprintf("%s LIMIT %d", sql, maxFetch), nil
	}

	loc := limitSuffixRe.FindStringSubmatchIndex(sql)
	if loc == nil {
		return "", errors.New(errRejectMsg)
	}
	// loc[2]:loc[3] = optional comma offset, loc[4]:loc[5] = count, loc[6]:loc[7] = optional OFFSET N
	countStr := sql[loc[4]:loc[5]]
	countVal, err := strconv.Atoi(countStr)
	if err != nil {
		return "", errors.New(errRejectMsg)
	}
	if countVal > maxFetch {
		countVal = maxFetch
	}
	prefix := sql[:loc[0]]
	commaOffset := ""
	if loc[2] >= 0 {
		commaOffset = sql[loc[2]:loc[3]] + ", "
	}
	offsetClause := ""
	if loc[6] >= 0 {
		offsetClause = sql[loc[6]:loc[7]]
	}
	return fmt.Sprintf("%sLIMIT %s%d%s", prefix, commaOffset, countVal, offsetClause), nil
}

// ValidateIdentifier ensures a table name is safe to interpolate into backticks (e.g. SHOW INDEX).
func ValidateIdentifier(name string) error {
	if name == "" || len(name) > 128 || !identRe.MatchString(name) {
		return errors.New("无效的表名，仅允许字母、数字、下划线和 $")
	}
	return nil
}
