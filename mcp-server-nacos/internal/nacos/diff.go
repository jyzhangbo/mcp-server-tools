package nacos

import (
	"fmt"
	"strings"
)

type DiffResult struct {
	LeftLabel  string `json:"leftLabel"`
	RightLabel string `json:"rightLabel"`
	Identical  bool   `json:"identical"`
	Added      int    `json:"added"`
	Removed    int    `json:"removed"`
	Masked     bool   `json:"masked"`
	Diff       string `json:"diff"`
}

type diffOp struct {
	kind byte // ' ', '-', '+'
	line string
}

// DiffLines computes a compact unified-style line diff between left and right text.
func DiffLines(leftLabel, leftText, rightLabel, rightText string, masked bool) *DiffResult {
	leftNorm := strings.ReplaceAll(leftText, "\r\n", "\n")
	rightNorm := strings.ReplaceAll(rightText, "\r\n", "\n")
	if leftNorm == rightNorm {
		return &DiffResult{
			LeftLabel:  leftLabel,
			RightLabel: rightLabel,
			Identical:  true,
			Masked:     masked,
			Diff:       "",
		}
	}

	a := strings.Split(leftNorm, "\n")
	b := strings.Split(rightNorm, "\n")

	// Trim common prefix & suffix for fast LCS on large configs.
	prefix := 0
	for prefix < len(a) && prefix < len(b) && a[prefix] == b[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(a)-prefix && suffix < len(b)-prefix && a[len(a)-1-suffix] == b[len(b)-1-suffix] {
		suffix++
	}

	midA := a[prefix : len(a)-suffix]
	midB := b[prefix : len(b)-suffix]

	var ops []diffOp
	for i := 0; i < prefix; i++ {
		ops = append(ops, diffOp{kind: ' ', line: a[i]})
	}

	// Guard against quadratic blowup on huge completely different files
	if len(midA)*len(midB) <= 4_000_000 {
		ops = append(ops, lcsDiff(midA, midB)...)
	} else {
		for _, l := range midA {
			ops = append(ops, diffOp{kind: '-', line: l})
		}
		for _, l := range midB {
			ops = append(ops, diffOp{kind: '+', line: l})
		}
	}

	for i := len(a) - suffix; i < len(a); i++ {
		ops = append(ops, diffOp{kind: ' ', line: a[i]})
	}

	added, removed := 0, 0
	changedIdx := make([]bool, len(ops))
	for i, op := range ops {
		if op.kind == '+' {
			added++
			changedIdx[i] = true
		} else if op.kind == '-' {
			removed++
			changedIdx[i] = true
		}
	}

	// Include 2 lines of context around each change.
	show := make([]bool, len(ops))
	for i, ch := range changedIdx {
		if !ch {
			continue
		}
		lo := i - 2
		if lo < 0 {
			lo = 0
		}
		hi := i + 2
		if hi >= len(ops) {
			hi = len(ops) - 1
		}
		for j := lo; j <= hi; j++ {
			show[j] = true
		}
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "--- %s\n+++ %s\n", leftLabel, rightLabel)
	inHunk := false
	for i, op := range ops {
		if !show[i] {
			inHunk = false
			continue
		}
		if !inHunk {
			sb.WriteString("@@\n")
			inHunk = true
		}
		sb.WriteByte(op.kind)
		sb.WriteString(op.line)
		sb.WriteByte('\n')
	}

	return &DiffResult{
		LeftLabel:  leftLabel,
		RightLabel: rightLabel,
		Identical:  false,
		Added:      added,
		Removed:    removed,
		Masked:     masked,
		Diff:       sb.String(),
	}
}

func lcsDiff(a, b []string) []diffOp {
	n, m := len(a), len(b)
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	var ops []diffOp
	i, j := 0, 0
	for i < n && j < m {
		if a[i] == b[j] {
			ops = append(ops, diffOp{kind: ' ', line: a[i]})
			i++
			j++
		} else if dp[i+1][j] >= dp[i][j+1] {
			ops = append(ops, diffOp{kind: '-', line: a[i]})
			i++
		} else {
			ops = append(ops, diffOp{kind: '+', line: b[j]})
			j++
		}
	}
	for ; i < n; i++ {
		ops = append(ops, diffOp{kind: '-', line: a[i]})
	}
	for ; j < m; j++ {
		ops = append(ops, diffOp{kind: '+', line: b[j]})
	}
	return ops
}
