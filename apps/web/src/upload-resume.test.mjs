import {test} from "node:test";
import assert from "node:assert/strict";
import {uploadResumable,resetUploadSessions,forgetUploadSession,isUploadActive} from "./upload-resume.ts";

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
