type Request = (path:string, init?:RequestInit)=>Promise<any>;
type Session = {id:string;chunkSize:number};
let sessions = new WeakMap<File,Map<string,Session>>();
const sessionIndex=new Map<string,{map:Map<string,Session>;key:string}>();
const activeTransfers=new Set<string>();
export function isUploadActive(id:string){return activeTransfers.has(id)}
export function forgetUploadSession(id:string){const entry=sessionIndex.get(id);if(entry?.map.get(entry.key)?.id===id)entry.map.delete(entry.key);sessionIndex.delete(id)}
export function resetUploadSessions(){sessions=new WeakMap();sessionIndex.clear()}

function validResult(result:any,session:Session,size:number){
 if(!result||result.id!==session.id||typeof result.path!=="string"||!result.path||result.size!==size||typeof result.checksum!=="string"||!/^[a-f0-9]{64}$/i.test(result.checksum))throw new Error("Catalog finalization did not return a valid stored file");
 return result;
}
function validOffset(offset:unknown,size:number,chunk:number):offset is number{
 return typeof offset==="number"&&Number.isSafeInteger(offset)&&offset>=0&&offset<=size&&(offset===size||offset%chunk===0);
}
async function timed(request:Request,path:string,init:RequestInit={},ms=300000){
 const controller=new AbortController(),timer=setTimeout(()=>controller.abort(),ms);
 try{return await request(path,{...init,signal:controller.signal})}finally{clearTimeout(timer)}
}
const pause=(attempt:number)=>new Promise<void>(resolve=>setTimeout(resolve,250*(attempt+1)));
export async function uploadResumable(request:Request,kind:string,file:File,onProgress:((n:number)=>void)|undefined,metadata:any){
 const key=JSON.stringify([kind,metadata]),byFile=sessions.get(file)||new Map<string,Session>();
 sessions.set(file,byFile);
 let session=byFile.get(key);
 if(!session){
  const created=await timed(request,"/api/content-transfers",{method:"POST",body:JSON.stringify({kind,name:file.name,size:file.size,metadata})});
  if(typeof created.id!=="string"||!created.id||!Number.isSafeInteger(created.chunk_size)||created.chunk_size<=0||created.chunk_size>64*1024*1024||created.offset!==0)throw new Error("Invalid upload session response");
  session={id:created.id,chunkSize:created.chunk_size};byFile.set(key,session);sessionIndex.set(session.id,{map:byFile,key});
 }
 const endpoint="/api/content-transfers/"+encodeURIComponent(session.id);
 const current=session;
 if(activeTransfers.has(current.id))throw new Error("This upload is already active");
 activeTransfers.add(current.id);
 const complete=(value:any)=>{const result=validResult(value,current,file.size);forgetUploadSession(current.id);onProgress?.(100);return result};
 async function status(){
  const state=await timed(request,endpoint);
  if(state.size!==file.size||!validOffset(state.offset,file.size,current.chunkSize))throw new Error("Unexpected server upload offset");
  return state;
 }
 try{
  let state=await status();
  if(state.completed)return complete(state.result);
  let offset=state.offset as number;
  onProgress?.(Math.min(99,Math.floor(offset/file.size*100)));
  while(offset<file.size){
   const end=Math.min(file.size,offset+current.chunkSize);
   let failure:unknown;
   for(let attempt=0;attempt<3;attempt++){
    try{
     const result=await timed(request,endpoint,{method:"PUT",headers:{"Content-Type":"application/octet-stream","Upload-Offset":String(offset)},body:file.slice(offset,end)});
     if(result.offset!==end)throw new Error("Unexpected upload offset");
     offset=end;failure=undefined;break;
    }catch(e){
     failure=e;
     try{state=await status();if(state.completed)return complete(state.result);if(state.offset===end){offset=end;failure=undefined;break}if(state.offset!==offset)throw new Error("Server upload offset changed unexpectedly")}
     catch(statusError){failure=statusError}
     if(attempt<2)await pause(attempt);
    }
   }
   if(failure)throw failure;
   onProgress?.(Math.min(99,Math.floor(offset/file.size*100)));
  }
  // All bytes are staged, but catalog publication is not yet verified.
  onProgress?.(99);
  let failure:unknown;
  for(let attempt=0;attempt<3;attempt++){
   try{return complete(await timed(request,endpoint+"/finish",{method:"POST"},1800000))}
   catch(e){
    failure=e;
    try{state=await status();if(state.completed)return complete(state.result)}catch(statusError){failure=statusError}
    if(attempt<2)await pause(attempt);
   }
  }
  throw failure;
 }catch(e){
  const message=e instanceof Error?e.message:String(e);
  // Preserve the same-file session in this tab. Do not delete a server-side
  // transfer on an ambiguous network failure or start a duplicate catalog row.
  throw new Error(message+". Retry with the same selected file and unchanged metadata to resume. If the session expired, verify the catalog before reselecting the file.");
 }finally{activeTransfers.delete(current.id)}
}
