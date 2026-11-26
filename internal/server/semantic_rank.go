package server

import (
 "math"
 "sort"
 "strings"
)

type searchInput struct {
 Query string `json:"query"`
 Edition string `json:"edition,omitempty"`
 Historical bool `json:"historical,omitempty"`
 Budget int `json:"budget,omitempty"`
}
type semanticItem struct {
 Material int64 `json:"material_id"`
 Name string `json:"name"`
 Family string `json:"family"`
 Edition string `json:"edition"`
 Language string `json:"language"`
 Current bool `json:"current"`
 SHA string `json:"sha256"`
 Semantic float64 `json:"semantic"`
 Lexical float64 `json:"lexical"`
 Score float64 `json:"score"`
 Start int `json:"range_start"`
 End int `json:"range_end"`
 Selected bool `json:"selected"`
 Reason string `json:"reason"`
 Content string `json:"content,omitempty"`
}
func channelScore(query,windows []vectorWindow)(float64,int,int){
 best:= -2.0
 var start,end int
 for _,w:=range windows {
  for _,q:=range query {
   var sum float64
   for i,v:=range w.V {sum+=float64(v)*float64(q.V[i])}
   if sum>best {best,start,end=sum,w.Start,w.End}
  }
 }
 return best,start,end
}
func applyRank(items []semanticItem, in searchInput) []semanticItem {
 // Preserve semantic-only candidates. Lexical evidence adds a bounded tie-breaking bonus.
 // Compare edition applicability before selecting either channel's candidate pool.
 eligible:=make([]semanticItem,0,len(items))
 rejected:=make([]semanticItem,0)
 for _,it:=range items{
  it.Score=it.Semantic+0.04*it.Lexical
  switch {
  case in.Edition!="" && !strings.EqualFold(it.Edition,in.Edition):
   it.Reason="edition_mismatch"
  case in.Edition=="" && it.Current==in.Historical:
   it.Reason="edition_scope"
  default:
   eligible=append(eligible,it); continue
  }
  rejected=append(rejected,it)
 }
 stable:=func(a,b semanticItem)bool{if a.Score!=b.Score{return a.Score>b.Score};return a.Material<b.Material}
 sort.Slice(rejected,func(i,j int)bool{return stable(rejected[i],rejected[j])})
 // Independent top-k candidate generation for each channel; one cannot veto the other.
 ids:=map[int64]bool{}
 for _,lex:=range []bool{false,true}{
  sort.Slice(eligible,func(i,j int)bool{
   a,b:=eligible[i],eligible[j]; if lex && a.Lexical!=b.Lexical{return a.Lexical>b.Lexical}
   if a.Semantic!=b.Semantic{return a.Semantic>b.Semantic};return a.Material<b.Material})
  for i,it:=range eligible {if i>=20 {break};if !lex || it.Lexical>0 {ids[it.Material]=true}}
 }
 pool:=make([]semanticItem,0,len(ids))
 var top float64
 for _,it:=range eligible {if ids[it.Material]{pool=append(pool,it);top=math.Max(top,it.Semantic)}}
 sort.Slice(pool,func(i,j int)bool{return stable(pool[i],pool[j])})
 // Abstention and coverage are separate from candidate membership.
 for i:=range pool {
  it:=&pool[i]
  switch {
  case top<0.66: it.Reason="insufficient_relevance"
  case it.Semantic<math.Max(0.53,top-0.16):it.Reason="weak_support"
  default: it.Reason="eligible"
  }
 }
 if len(rejected)>5 {rejected=rejected[:5]}
 return append(pool,rejected...)
}
