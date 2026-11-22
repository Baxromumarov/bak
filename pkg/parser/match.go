package parser

import (
	"strings"

	"github.com/baxromumarov/bak/pkg/ast"
	"github.com/baxromumarov/bak/pkg/lexer"
	"github.com/baxromumarov/bak/pkg/token"
)

func languageVersion(source string) string {
	for _, line := range strings.Split(source, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if !strings.HasPrefix(trimmed, "//") {
			break
		}
		rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "//"))
		version, ok := strings.CutPrefix(rest, "bak:language ")
		if !ok {
			continue
		}
		version = strings.TrimSpace(version)
		if version != "" {
			return version
		}
	}
	return "0.1"
}

type parserMark struct {
	lex         lexer.Mark
	cur         token.Token
	peek        token.Token
	peek2       token.Token
	peek3       token.Token
	errors      int
	diagnostics int
	recent      []token.Token
}

func (p *Parser) mark() parserMark {
	return parserMark{
		lex:         p.l.Mark(),
		cur:         p.curToken,
		peek:        p.peekToken,
		peek2:       p.peek2Token,
		peek3:       p.peek3Token,
		errors:      len(p.errors),
		diagnostics: p.emitter.Len(),
		recent:      append([]token.Token(nil), p.recentTokens...),
	}
}

func (p *Parser) restore(mark parserMark) {
	p.l.Restore(mark.lex)
	p.curToken = mark.cur
	p.peekToken = mark.peek
	p.peek2Token = mark.peek2
	p.peek3Token = mark.peek3
	if mark.errors >= 0 && mark.errors <= len(p.errors) {
		p.errors = p.errors[:mark.errors]
	}
	p.emitter.Truncate(mark.diagnostics)
	p.recentTokens = mark.recent
}

// tryMatchExpression parses `match scrutinee { pattern -> body ... }` when the
// current identifier is the contextual word match. A failed attempt leaves the
// parser on that identifier so it remains an ordinary name.
func (p *Parser) tryMatchExpression(matchToken token.Token) *ast.MatchExpression {
	mark := p.mark()
	p.nextToken()
	scrutinee := p.parseExpression(LOWEST)
	if scrutinee == nil || !p.peekTokenIs(token.LBRACE) {
		p.restore(mark)
		return nil
	}
	expr := &ast.MatchExpression{Token: matchToken, Value: scrutinee}
	if !p.expectPeek(token.LBRACE) {
		return expr
	}
	if p.peekTokenIs(token.RBRACE) {
		p.nextToken()
		return expr
	}
	p.nextToken()
	for !p.curTokenIs(token.RBRACE) && !p.curTokenIs(token.EOF) {
		arm := &ast.MatchArm{Token: p.curToken}
		arm.Pattern = p.parseExpression(LOWEST)
		if arm.Pattern == nil || !p.expectPeek(token.ARROW) {
			before := p.curToken
			p.nextToken()
			if p.curToken.Type == before.Type && p.curToken.Line == before.Line && p.curToken.Column == before.Column {
				break
			}
			continue
		}
		p.nextToken()
		arm.Body = p.parseExpression(LOWEST)
		expr.Arms = append(expr.Arms, arm)
		if p.peekTokenIs(token.COMMA) {
			p.nextToken()
		}
		if p.peekTokenIs(token.RBRACE) {
			p.nextToken()
			break
		}
		if p.peekTokenIs(token.EOF) {
			break
		}
		p.nextToken()
	}
	return expr
}
