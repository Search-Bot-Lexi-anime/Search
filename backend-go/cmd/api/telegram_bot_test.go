package main

import (
	"reflect"
	"testing"
)

func TestSplitBotCommand(t *testing.T) {
	command,arg:=splitBotCommand("/settings@LexiBot now")
	if command!="settings"||arg!="now"{t.Fatalf("got %q %q",command,arg)}
}
func TestSplitAliasesDeduplicatesAndTrims(t *testing.T) {
	got:=splitAliases("One, Two\n one ,,Three")
	want:=[]string{"One","Two","Three"}
	if !reflect.DeepEqual(got,want){t.Fatalf("got %#v want %#v",got,want)}
}
func TestNormalizeSearchAndTokenOverlap(t *testing.T) {
	if got:=normalizeSearch("  Attack   on   Titan ");got!="attack on titan"{t.Fatalf("normalize=%q",got)}
	if got:=tokenOverlap("attack on titan","titan attack");got!=66{t.Fatalf("overlap=%d",got)}
}
