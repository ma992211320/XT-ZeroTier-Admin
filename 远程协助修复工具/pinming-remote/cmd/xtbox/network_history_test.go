package main

import (
 "os"
 "testing"
)
func TestLeftNetworkHistory(t *testing.T){
 t.Setenv("APPDATA",t.TempDir())
 item:=networkItem{ID:"001122334455AABB",Name:"办公网络",Addresses:[]string{"192.168.42.242/24"}}
 if err:=updateNetworkHistory(item,true);err!=nil{t.Fatal(err)}
 history:=leftNetworks(nil);if len(history)!=1||history[0].ID!="001122334455aabb"||history[0].Name!="办公网络"||len(history[0].Addresses)!=0{t.Fatal(history)}
 if _,err:=os.ReadFile(networkHistoryPath());err!=nil{t.Fatal("history must survive restarts",err)}
 if err:=updateNetworkHistory(item,true);err!=nil{t.Fatal(err)};if len(leftNetworks(nil))!=1{t.Fatal("duplicate history")}
 if len(leftNetworks([]networkItem{item}))!=0{t.Fatal("a currently joined network must not show as exited")}
 if err:=updateNetworkHistory(item,false);err!=nil{t.Fatal(err)};if len(leftNetworks(nil))!=0{t.Fatal("rejoin must remove the exited record")}
 if updateNetworkHistory(networkItem{ID:"invalid"},true)==nil{t.Fatal("invalid ID accepted")}
 if err:=os.WriteFile(networkHistoryPath(),[]byte("corrupted"),0600);err!=nil{t.Fatal(err)};if len(leftNetworks(nil))!=0{t.Fatal("corrupt history should not fabricate records")}
}
