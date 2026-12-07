package main

import "testing"

func TestGoMatcherNormalizesUnicodeAndPunctuation(t *testing.T) {
	if got:=cleanBotQuery(" Ａttack—ON Titan! ");got!="attack on titan"{t.Fatalf("normalized=%q",got)}
}
func TestGoMatcherUsesRatioAndTokenSort(t *testing.T) {
	if got:=editRatio("attack on titan","attack on titans");got<90{t.Fatalf("near-match ratio=%v",got)}
	if got:=tokenSortRatio("attack on titan","titan attack on");got<95{t.Fatalf("token-sort ratio=%v",got)}
}
func TestGoMatcherRejectsUnrelatedSingleWord(t *testing.T) {
	if score:=wRatio("ranma","ramparts");score>=90{t.Fatalf("unrelated score too high: %v",score)}
}
