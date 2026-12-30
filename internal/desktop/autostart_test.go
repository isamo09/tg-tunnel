package desktop
import ("path/filepath";"testing")
func TestStartupFileLifecycle(t *testing.T){
 path:=filepath.Join(t.TempDir(),"autostart","test")
 content:=[]byte("only lanNet")
 if e:=writeStartupFile(path,content,true);e!=nil{t.Fatal(e)}
 if !fileStartupEnabled(path,content){t.Fatal("startup missing")}
 if fileStartupEnabled(path,[]byte("different path")){t.Fatal("wrong executable reported enabled")}
 if e:=writeStartupFile(path,content,false);e!=nil{t.Fatal(e)}
 if fileStartupEnabled(path,content){t.Fatal("startup still enabled")}
 if e:=writeStartupFile(path,content,false);e!=nil{t.Fatal(e)}
}
