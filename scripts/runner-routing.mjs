// GitHub-hosted control plane only. Each actual platform job is independently
// dispatched; no admin/PAT or signing credentials enter this router.
import {pathToFileURL} from "node:url";
import {setTimeout as sleep} from "node:timers/promises";
import {randomUUID} from "node:crypto";

const queueMs=45_000;
const pollMs=3000;
const completed=r=>r.status==="completed";
export function disposition(run,jobs,elapsed,limit=queueMs){
 if(completed(run)){
  if(run.conclusion==="success"){if(!jobs.length||jobs.some(j=>j.status!=="completed"))return "wait";return jobs.length===1&&jobs[0].conclusion==="success"?"success":"fail";}
  // A failed check or signing step is not a machine outage. Only explicitly
  // infrastructure-only outcomes before steps ran permit another worker.
  if(["startup_failure","stale"].includes(run.conclusion)&&!jobs.some(j=>j.steps?.some(s=>s.started_at&&s.status!=="queued")))return "fallback";
  return "fail";
 }
 if(elapsed>=limit&&jobs.every(j=>j.status==="queued"||j.status==="waiting"||j.status==="pending")&&["queued","requested","waiting","pending","in_progress"].includes(run.status))return "cancel-queued";
 return "wait";
}
export async function routeTarget({local,cloud,api,inputs,workflow,clock=Date.now,pause=sleep,queueLimit=queueMs,retryFailure=false,log=console.log}){
 const start=async target=>{
  const result=await api.dispatch(workflow,{...inputs,target,request:randomUUID()});
  if(!Number.isSafeInteger(result.workflow_run_id))throw Error("Dispatch did not return an exact run ID; refusing duplicate dispatch");
  log(target+" run "+result.workflow_run_id);
  return result.workflow_run_id;
 };
 async function watch(id,target,isLocal){
  const began=clock(),deadline=began+40*60_000;
  for(;;){
   const run=await api.run(id),jobs=await api.jobs(id);
   const state=disposition(run,jobs,clock()-began,queueLimit);
   if(state==="success")return true;
   if(state==="fail"){
    if(isLocal&&retryFailure&&run.conclusion==="failure"){
     log("::warning::Local check failed (run "+id+"); repeating the full check on hosted Linux");
     return false;
    }
    throw Error(target+" concluded "+run.conclusion+" (run "+id+"); no fallback for failed checks");
   }
   if(state==="fallback"){if(isLocal)return false;throw Error(target+" infrastructure startup failed (run "+id+")");}
   if(isLocal&&state==="cancel-queued"){
    // Re-read right before cancellation. Never cancel a known running job
    // just because the queue deadline elapsed.
    const latest=await api.run(id),freshJobs=await api.jobs(id);
    if(disposition(latest,freshJobs,clock()-began,queueLimit)!=="cancel-queued")continue;
    await api.cancel(id);
    const stopAt=clock()+60_000;
    for(;;){
     const final=await api.run(id);
     if(completed(final)){
      const finalJobs=await api.jobs(id);
      if(final.conclusion==="success"&&finalJobs.length===1&&finalJobs[0].conclusion==="success")return true;
      if(final.conclusion!=="cancelled"||finalJobs.some(j=>j.steps?.some(s=>s.started_at&&s.status!=="queued")))throw Error("Local job started or changed during cancellation; inspect run "+id+" before retrying");
      log("Local queue timed out; cancelled "+id+", transferring only "+target);
      return false;
     }
     if(clock()>=stopAt)throw Error("Cancellation not confirmed; refusing parallel execution");
     await pause(pollMs);
    }
   }
   if(clock()>=deadline)throw Error(target+" did not finish within coordinator deadline (run "+id+")");
   await pause(pollMs);
  }
 }
 if(local&&await watch(await start(local),local,true))return;
 if(!await watch(await start(cloud),cloud,false))throw Error("Hosted worker did not succeed");
}
// GitHub Actions read endpoints are eventually consistent after dispatch.
// Never retry a mutating request: a lost response can mean it already ran.
export async function retryRead(read,{pause=sleep,attempts=7}={}){
 for(let i=0;;i++){
  try{return await read()}catch(e){
   const retryable=e.status===404||e.status===429||e.status>=500||e.name==="TimeoutError"||e.name==="AbortError"||e instanceof TypeError;
   if(!retryable||i>=attempts-1)throw e;
   await pause(Math.min(5000,500*2**i));
  }
 }
}
function githubAPI(){
 const repo=process.env.GITHUB_REPOSITORY,token=process.env.GH_TOKEN;
 if(!/^[\w.-]+\/[\w.-]+$/.test(repo||"")||!token)throw Error("Missing repository or workflow token");
 async function request(path,method="GET",body,allow404=false){
  const once=async()=>{
   const r=await fetch("https://api.github.com/repos/"+repo+path,{method,headers:{Authorization:"Bearer "+token,Accept:"application/vnd.github+json","X-GitHub-Api-Version":"2026-03-10","Content-Type":"application/json"},body:body?JSON.stringify(body):undefined,signal:AbortSignal.timeout(20_000),redirect:"error"});
   if(allow404&&r.status===404)return null;
   if(!r.ok){const e=Error(method+" "+path+" failed: "+r.status);e.status=r.status;throw e}
   return r.status===204||r.status===202?{}:await r.json();
  };
  return method==="GET"?retryRead(once):once();
 }
 return {
  dispatch:(workflow,inputs)=>request("/actions/workflows/"+workflow+"/dispatches","POST",{ref:"main",inputs,return_run_details:true}),
  run:id=>request("/actions/runs/"+id),
  jobs:async id=>(await request("/actions/runs/"+id+"/jobs?per_page=100")).jobs,
  cancel:id=>request("/actions/runs/"+id+"/cancel","POST"),

 };
}
async function main(){
 const api=githubAPI(),mode=process.argv[2],sha=process.env.SOURCE_SHA||process.env.GITHUB_SHA;
 if(!["test","release"].includes(mode)||! /^[a-f0-9]{40}$/.test(sha||""))throw Error("Invalid mode or SHA");
 const inputs={sha};
 if(mode==="release"){
  inputs.tag=process.env.RELEASE_TAG||"";
  inputs.publish=process.env.PUBLISH==="true"?"true":"false";
  if(inputs.publish==="true"&&!/^v[0-9]+\.[0-9]+\.[0-9]+$/.test(inputs.tag))throw Error("Invalid release tag");
 }
 await routeTarget({api,workflow:mode+"-worker.yml",inputs,retryFailure:mode==="test"||inputs.publish==="false",local:process.env.FORCE_CLOUD==="true"?null:"local",cloud:"cloud"});
}
if(import.meta.url===pathToFileURL(process.argv[1]||"").href)main().catch(e=>{console.error(e.message);process.exitCode=1});
