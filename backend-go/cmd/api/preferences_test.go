package main

import(
 "strings"
 "testing"
)

func TestSingleStringPreferenceRoundTripAndTenUnique(t *testing.T){
 events:=[]preferenceEvent{}
 for _,id:=range []string{"a","b","c","d","e","f","g","h","i","j"}{
  events=touchPreference(events,id,id=="j",[]string{"Romance","Action"})
 }
 events=touchPreference(events,"a",true,[]string{"Romance","Action"})
 if len(events)!=10||events[0].ID!="a"{t.Fatalf("repeat must move to top without duplicate: %#v",events)}
 events=touchPreference(events,"k",false,[]string{"Comedy"})
 if len(events)!=10||events[0].ID!="k"{t.Fatalf("must cap at ten events: %#v",events)}
 for _,e:=range events{if e.ID=="b"{t.Fatal("oldest entry was not evicted")}}
 raw:=encodePreference(events)
 if strings.Contains(raw,"[")||strings.Contains(raw,"{"){t.Fatal("PR must remain one scalar string")}
 if !strings.Contains(raw,"romance:9")||!strings.Contains(raw,"action:9")||!strings.Contains(raw,"comedy:1"){t.Fatalf("wrong genre scores: %q",raw)}
 decoded:=parsePreference(raw)
 if len(decoded)!=10||decoded[1].ID!="a"||!decoded[1].Saved{t.Fatalf("PR history roundtrip failed: %#v",decoded)}
 if len(preferenceSaved(decoded))!=2{t.Fatal("saved flags lost")}
}
func TestPreferenceRepeatDoesNotDoubleCount(t *testing.T){
 events:=touchPreference(nil,"my-anime",true,[]string{"Action","Action","Romance"})
 events=touchPreference(events,"my-anime",true,[]string{"Action","Romance"})
 raw:=encodePreference(events)
 if len(events)!=1||!strings.HasPrefix(raw,"action:1,romance:1|"){t.Fatalf("duplicate counts in %q",raw)}
}
func TestPreferenceIDsAreBoundedAndSafe(t *testing.T){
 events:=[]preferenceEvent{{ID:"hi|bad",Saved:true,Genres:[]string{"Action"}}}
 if strings.Contains(encodePreference(events),"hi|bad"){t.Fatal("unsafe delimiter accepted")}
}

func TestWatchThenSavePreservesOnePreferenceRecord(t *testing.T){
 events:=touchPreference(nil,"one-piece",false,[]string{"Adventure"})
 events=touchPreference(events,"one-piece",true,[]string{"Adventure"})
 raw:=encodePreference(events)
 if len(events)!=1||!strings.Contains(raw,"one-piece~b~adventure"){t.Fatal(raw)}
 decoded:=parsePreference(raw)
 if len(decoded)!=1||!decoded[0].Saved||!decoded[0].Watched{t.Fatalf("watched and saved flag lost: %#v",decoded)}
 decoded[0].Saved=false
 if got:=encodePreference(decoded);!strings.Contains(got,"one-piece~w~adventure"){t.Fatal("Unsave erased watch history: "+got)}
}
