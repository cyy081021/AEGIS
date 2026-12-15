package exportcheck

import("archive/zip";"bytes";"context";"encoding/json";"testing";"github.com/cyy081021/AEGIS/internal/workflow")

func queryZip(t *testing.T, files map[string]string) []byte {
 t.Helper();var b bytes.Buffer;w:=zip.NewWriter(&b)
 for name,body:=range files{f,e:=w.Create(name);if e!=nil{t.Fatal(e)};if _,e=f.Write([]byte(body));e!=nil{t.Fatal(e)}}
 if e:=w.Close();e!=nil{t.Fatal(e)};return b.Bytes()
}
func TestMaterialQueryReadsActualPinnedLines(t *testing.T){
 raw:=queryZip(t,map[string]string{"src/a.php":"first\nsecond\nthird\n","asset.bin":"\x00\xff"})
 for _,q:=range []materialQueryArgs{{Op:"list"},{Op:"search",Query:"second"},{Op:"read",Path:"src/a.php",StartLine:2,MaxLines:1}}{
  got,e:=querySourceArchive(context.Background(),raw,workflow.SHA256(string(raw)),q);if e!=nil{t.Fatal(e)}
  var result map[string]any;if e=json.Unmarshal(got,&result);e!=nil{t.Fatal(e)}
  if q.Op=="read"&&(result["content"]!="second\n"||result["next_line"]!=float64(3)){t.Fatal(string(got))}
  if q.Op=="search"&&(result["total"]!=float64(1)||result["skipped_nontext"]!=float64(1)){t.Fatal(string(got))}
 }
 if _,e:=querySourceArchive(context.Background(),raw,"x",materialQueryArgs{Op:"read",Path:"../secret",StartLine:1,MaxLines:1});e==nil{t.Fatal("escaped snapshot")}
 bad:=queryZip(t,map[string]string{"../escape":"data"});if _,e:=querySourceArchive(context.Background(),bad,"x",materialQueryArgs{Op:"list"});e==nil{t.Fatal("accepted traversal entry")}
}
func TestMaterialQueryArgumentBoundary(t *testing.T){
 for _,raw:=range []string{`{"op":"read","path":"a","command":"whoami"}`,`{"op":"search","query":""}`,`{"op":"read","path":"a","max_lines":201}`,`{"op":"list","path":"a"}`} {
  var args map[string]json.RawMessage;json.Unmarshal([]byte(raw),&args);if _,_,e:=decodeMaterialQuery(args);e==nil{t.Fatal(raw)}
 }
}
