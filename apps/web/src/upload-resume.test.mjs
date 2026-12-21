import {test} from "node:test";
import assert from "node:assert/strict";
import {uploadResumable,resetUploadSessions,forgetUploadSession,isUploadActive,resumeVerifiedUpload} from "./upload-resume.ts";

test("same file retries preserve acknowledged bytes and recover lost finish response",async()=>{
 resetUploadSessions();
 const file=new File(["abcdefgh"],"image.iso"),metadata={name:"image"};
 let created=0,offset=0,finished=false,block=true;
 const writes=[];
 const receipt={id:"transfer-1",path:"/stored/image.iso",size:8,checksum:"a".repeat(64)};
 const request=async(path,init={})=>{
  if(path==="/api/content-transfers"){created++;return {id:"transfer-1",chunk_size:4,offset:0}}
  if(init.method==="PUT"){
   const start=Number(init.headers["Upload-Offset"]);writes.push(start);
   if(start===4&&block)throw new Error("disconnected");
   assert.equal(start,offset);offset+=init.body.size;return {offset};
  }
  if(path.endsWith("/finish")){finished=true;throw new Error("lost reply after commit")}
  assert.notEqual(init.method,"DELETE");
  return finished?{size:8,offset:8,completed:true,result:receipt}:{size:8,offset};
 };
 await assert.rejects(uploadResumable(request,"iso",file,undefined,metadata),/Retry with the same selected file/);
 assert.equal(offset,4);block=false;
 assert.deepEqual(await uploadResumable(request,"iso",file,undefined,metadata),receipt);
 assert.equal(created,1);assert.equal(writes.filter(x=>x===0).length,1);
});

test("ambiguous accepted chunk is reconciled without retransmission",async()=>{
 resetUploadSessions();
 const file=new File(["abcd"],"image.iso");let offset=0,writes=0;
 const receipt={id:"transfer-2",path:"/stored/image.iso",size:4,checksum:"b".repeat(64)};
 const request=async(path,init={})=>{
  if(path==="/api/content-transfers")return {id:"transfer-2",chunk_size:4,offset:0};
  if(init.method==="PUT"){writes++;offset=4;throw new Error("lost chunk response")}
  if(path.endsWith("/finish"))return receipt;
  return {size:4,offset};
 };
 assert.deepEqual(await uploadResumable(request,"iso",file,undefined,{}),receipt);
 assert.equal(writes,1);
});

test("discarding an idle transfer allows the same file to start a fresh session",async()=>{
 resetUploadSessions();
 const file=new File(["abcd"],"image.iso");let created=0,block=true;
 const request=async(path,init={})=>{
  if(path==="/api/content-transfers"){created++;return {id:"transfer-"+created,chunk_size:4,offset:0}}
  if(init.method==="PUT"){assert.equal(isUploadActive("transfer-"+created),true);if(block)throw new Error("offline");return {offset:4}}
  if(path.endsWith("/finish"))return {id:"transfer-"+created,path:"/stored/image.iso",size:4,checksum:"a".repeat(64)};
  return {size:4,offset:0}
 };
 await assert.rejects(uploadResumable(request,"iso",file,undefined,{}));
 assert.equal(isUploadActive("transfer-1"),false);
 forgetUploadSession("transfer-1");block=false;
 const result=await uploadResumable(request,"iso",file,undefined,{});
 assert.equal(result.id,"transfer-2");assert.equal(created,2);
});

const sha=async(text)=>Array.from(new Uint8Array(await crypto.subtle.digest("SHA-256",new TextEncoder().encode(text))),b=>b.toString(16).padStart(2,"0")).join("");
test("reselected file verifies staged prefix and entire upload before finish",async()=>{
 resetUploadSessions();
 const file=new File(["abcdefgh"],"image.iso");let offset=4,verified=0,finished=false;
 const receipt={id:"existing",path:"/stored/image.iso",size:8,checksum:"a".repeat(64)};
 const first=await sha("abcd"),last=await sha("efgh");
 const request=async(path,init={})=>{
  if(path.endsWith("/prefix")){verified++;return {id:"existing",name:"image.iso",size:8,offset,chunk_size:4,digests:offset===4?[first]:[first,last]}}
  if(init.method==="PUT"){assert.equal(Number(init.headers["Upload-Offset"]),4);offset=8;return {offset}}
  if(path.endsWith("/finish")){assert.equal(verified,2);finished=true;return receipt}
  return {offset,size:8};
 };
 assert.deepEqual(await resumeVerifiedUpload(request,"existing",file),receipt);
 assert.equal(finished,true);
});
test("reselected same-name wrong bytes fail before upload",async()=>{
 const file=new File(["xxxxefgh"],"image.iso");
 const first=await sha("abcd");
 let writes=0;
 const request=async(path,init={})=>{
  if(init.method==="PUT")writes++;
  return {id:"existing",name:"image.iso",size:8,offset:4,chunk_size:4,digests:[first]};
 };
 await assert.rejects(resumeVerifiedUpload(request,"existing",file),/does not match staged bytes/);
 assert.equal(writes,0);
});
test("final verification rejects bytes uploaded by a concurrent client",async()=>{
 const file=new File(["abcdefgh"],"image.iso");let offset=4,finished=false;
 const first=await sha("abcd"),wrong=await sha("xxxx");
 const request=async(path,init={})=>{
  if(path.endsWith("/prefix"))return {id:"race",name:"image.iso",size:8,offset,chunk_size:4,digests:offset===4?[first]:[first,wrong]};
  if(init.method==="PUT"){offset=8;throw new Error("chunk response lost")}
  if(path.endsWith("/finish")){finished=true;throw new Error("must not finalize")}
  return {offset,size:8};
 };
 await assert.rejects(resumeVerifiedUpload(request,"race",file),/does not match staged bytes/);
 assert.equal(finished,false);
});

test("replacement sessions are scoped to their catalog target",async()=>{
 resetUploadSessions();
 const file=new File(["abcd"],"image.iso"),targets=[];
 let offset=0,id="";
 const request=async(path,init={})=>{
  if(path==="/api/content-transfers"){const body=JSON.parse(init.body);targets.push(body.target_id);id="replacement-"+targets.length;offset=0;return {id,chunk_size:4,offset}}
  if(init.method==="PUT"){offset=4;return {offset}}
  if(path.endsWith("/finish"))return {id,path:"/stored/"+id,size:4,checksum:"a".repeat(64)};
  return {offset,size:4};
 };
 await uploadResumable(request,"iso",file,undefined,{},"target-a");
 await uploadResumable(request,"iso",file,undefined,{},"target-b");
 assert.deepEqual(targets,["target-a","target-b"]);
});

test("simultaneous same-file starts create only one transfer",async()=>{
 resetUploadSessions();
 const file=new File(["abcd"],"image.iso");
 let release,created=0,offset=0;
 const gate=new Promise(resolve=>{release=resolve});
 const request=async(path,init={})=>{
  if(path==="/api/content-transfers"){created++;await gate;return {id:"concurrent",chunk_size:4,offset:0}}
  if(init.method==="PUT"){offset=4;return {offset}}
  if(path.endsWith("/finish"))return {id:"concurrent",path:"/stored/image.iso",size:4,checksum:"a".repeat(64)};
  return {offset,size:4};
 };
 const first=uploadResumable(request,"iso",file,undefined,{name:"test"});
 try{
  await assert.rejects(uploadResumable(request,"iso",file,undefined,{name:"test"}),/already being created/);
  assert.equal(created,1);
 }finally{release()}
 await first;
 assert.equal(created,1);
});

test("prefix verification reserves a transfer and releases it on failure",async()=>{
 const file=new File(["abcd"],"image.iso");
 let release,reads=0;
 const gate=new Promise(resolve=>{release=resolve});
 const request=async()=>{reads++;await gate;throw new Error("offline")};
 const first=resumeVerifiedUpload(request,"verification-race",file);
 try{
  assert.equal(isUploadActive("verification-race"),true);
  await assert.rejects(resumeVerifiedUpload(request,"verification-race",file),/already active/);
  assert.equal(reads,1);
 }finally{release()}
 await assert.rejects(first,/offline/);
 assert.equal(isUploadActive("verification-race"),false);
});
