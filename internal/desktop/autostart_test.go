package desktop
import ("os";"path/filepath";"testing")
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

func TestLoginFlag(t *testing.T) {
 original:=os.Args
 defer func(){os.Args=original}()
 os.Args=[]string{"lanNet"}
 if StartMinimized(){t.Fatal("manual launch hidden")}
 os.Args=append(os.Args,trayArg)
 if !StartMinimized(){t.Fatal("login flag ignored")}
}
