package main

import (
	"sort"
	"strings"
	"unicode"

	"go.mongodb.org/mongo-driver/bson"
)

func normalizeSearchText(value string) string {
	var out strings.Builder
	space := true
	for _, r := range strings.ToLower(value) {
		if unicode.IsLetter(r) || unicode.IsNumber(r) || r == '_' {
			out.WriteRune(r)
			space = false
		} else if unicode.IsSpace(r) && !space {
			out.WriteByte(' ')
			space = true
		}
	}
	return strings.TrimSpace(out.String())
}

func levenshteinDistance(a, b []rune) int {
	if len(a) > len(b) { a, b = b, a }
	previous := make([]int, len(a)+1)
	for i := range previous { previous[i] = i }
	for row, rb := range b {
		current := make([]int, len(a)+1)
		current[0] = row+1
		for col, ra := range a {
			cost := 0
			if ra != rb { cost = 1 }
			deletion, insertion, substitution := previous[col+1]+1, current[col]+1, previous[col]+cost
			current[col+1] = deletion
			if insertion < current[col+1] { current[col+1] = insertion }
			if substitution < current[col+1] { current[col+1] = substitution }
		}
		previous = current
	}
	return previous[len(a)]
}

func similarityPercent(a, b string) int {
	ar, br := []rune(a), []rune(b)
	if len(ar)==0 || len(br)==0 { return 0 }
	maxLen := len(ar); if len(br)>maxLen { maxLen=len(br) }
	return (maxLen-levenshteinDistance(ar,br))*100/maxLen
}

func fuzzyAliasScore(query, alias string) int {
	if query == "" { return 0 }
	candidate := normalizeSearchText(alias)
	if candidate=="" { return 0 }
	if candidate==query { return 100 }
	if strings.HasPrefix(candidate,query) { return 96 }
	if strings.Contains(candidate,query) { return 90 }
	best := similarityPercent(query,candidate)
	// Compare against individual title words as well, which helps short queries
	// against long multi-word titles without accepting unrelated substrings.
	for _, word := range strings.Fields(candidate) {
		score := similarityPercent(query,word)
		if score>best { best=score }
	}
	return best
}

func rankFuzzyCandidates(query string, candidates []bson.M, limit int) ([]map[string]any, bool, int) {
	normalized := normalizeSearchText(query)
	if normalized == "" { return []map[string]any{}, false, 0 }
	threshold := 62
	if len([]rune(normalized))<=4 { threshold=55 }
	ranked := make([]map[string]any,0,len(candidates))
	for _, anime := range candidates {
		aliases := []string{}
		for _, key := range []string{"title","anilist_query","title_english","title_romaji","title_japanese","title_hindi"} {
			if value,ok:=anime[key].(string);ok { aliases=append(aliases,value) }
		}
		for _, key := range []string{"alt_titles","search_aliases"} {
			switch values:=anime[key].(type) {
			case []any: for _,value:=range values { if text,ok:=value.(string);ok { aliases=append(aliases,text) } }
			case bson.A: for _,value:=range values { if text,ok:=value.(string);ok { aliases=append(aliases,text) } }
			case []string: aliases=append(aliases,values...)
			}
		}
		best:=0
		for _,alias:=range aliases { if score:=fuzzyAliasScore(normalized,alias);score>best{best=score} }
		for _,key:=range []string{"genres","categories"} {
			switch values:=anime[key].(type) {
			case []any: for _,value:=range values { if text,ok:=value.(string);ok&&strings.Contains(normalizeSearchText(text),normalized)&&68>best{best=68} }
			case bson.A: for _,value:=range values { if text,ok:=value.(string);ok&&strings.Contains(normalizeSearchText(text),normalized)&&68>best{best=68} }
			case []string: for _,text:=range values { if strings.Contains(normalizeSearchText(text),normalized)&&68>best{best=68} }
			}
		}
		if best>=threshold { anime["search_score"]=best;ranked=append(ranked,anime) }
	}
	sort.SliceStable(ranked,func(i,j int)bool{
		left,_:=ranked[i]["search_score"].(int);right,_:=ranked[j]["search_score"].(int)
		if left!=right{return left>right}
		lt,_:=ranked[i]["title"].(string);rt,_:=ranked[j]["title"].(string)
		return strings.ToLower(lt)<strings.ToLower(rt)
	})
	total:=len(ranked)
	hasMore:=total>limit
	if hasMore { ranked=ranked[:limit] }
	return ranked,hasMore,total
}
