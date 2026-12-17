import { execFileSync } from "node:child_process";
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { gunzipSync } from "node:zlib";
import { fileURLToPath, pathToFileURL } from "node:url";
import { chromium } from "../../../frontend/node_modules/@playwright/test/index.mjs";

const here=(name)=>fileURLToPath(new URL(name,import.meta.url));
const full=process.argv.includes("--final");
const output=fileURLToPath(new URL("../../../.build/smart-view-relationships/",import.meta.url));
const folder=join(output,full?"local-final":"preview");
mkdirSync(folder,{recursive:true,mode:0o700});
const dims=full?[2880,1800]:[1440,900];
const fps=24,frames=288;
const evidence=JSON.parse(gunzipSync(readFileSync(here("demo-frames.json.gz"))).toString("utf8"));
// Freeze the source renderer used for the approved preview; not the moving working copy.
const compSource=here("glass-offline.html");
const driver=await chromium.launch({channel:"chrome",headless:true,args:["--headless=new","--use-angle=metal","--enable-webgl","--ignore-gpu-blocklist","--hide-scrollbars","--font-render-hinting=none"]});
try{
  const twin=await driver.newPage({viewport:{width:1280,height:800},deviceScaleFactor:3,colorScheme:"dark",reducedMotion:"reduce"});
  const composition=await driver.newPage({viewport:{width:dims[0],height:dims[1]},deviceScaleFactor:1});
  for(const page of [twin,composition]){
    page.on("pageerror",e=>console.error(e));
    await page.route("**/*",request=>{const url=request.request().url();return /^file:|^data:|^blob:/.test(url)?request.continue():request.abort();});
  }
  await twin.goto(pathToFileURL(here("twin.html")).href);
  const spec=await twin.evaluate((a)=>window.configureTwin(a),evidence);
  await twin.evaluate(()=>document.fonts.ready);
  await composition.goto(pathToFileURL(compSource).href);
  await composition.evaluate((d)=>window.initCompositor(...d),dims);
  await composition.evaluate((s)=>window.configureCompositor(s),spec);
  const gpu=await composition.evaluate(()=>{
    const gl=document.getElementById("glcanvas").getContext("webgl2");
    const info=gl.getExtension("WEBGL_debug_renderer_info");
    return info?gl.getParameter(info.UNMASKED_RENDERER_WEBGL):"WebGL2 renderer";
  });
  console.log("GPU:",gpu);
  writeFileSync(join(folder,"shot-plan.json"),JSON.stringify(spec,null,2));
  const toPng=async(t)=>{
    await twin.evaluate((sec)=>window.renderAt(sec),t);
    return await twin.screenshot({type:"png",animations:"disabled"});
  };
  const composite=async(t,i)=>{
    const png=await toPng(t);
    const b64=png.toString("base64");
    const meta=await composition.evaluate(([tex,sec,f])=>window.composeFrame(tex,sec,f,false,"image/png",1),[b64,t,i]);
    const parts=[];
    for(let offset=0;offset<meta.length;offset+=2000000){
      parts.push(await composition.evaluate(([o,n])=>window.readChunk(o,n),[offset,2000000]));
    }
    return Buffer.from(parts.join(""),"base64");
  };
  // Check repeatability and seam state without committing to rendering the whole clip.
  if(!full){
    const [once,later,opening,loop]=await Promise.all([1.75,13.75,0,12].reduce((p,t)=>{p.push((p.length?p.at(-1).then(()=>toPng(t)):toPng(t)));return p;},[]));
    if(!once.equals(later)||!opening.equals(loop)) throw Error("renderAt timing is not exactly repeatable");
    console.log("Twin replay: t=0/12 and t=1.75/13.75 are PNG-byte-identical");
    writeFileSync(join(folder,"00-3840x2400-twin-evidence.png"),once);
  }
  const jobs=full?Array.from({length:frames},(_,i)=>({t:i/fps,i,name:"frame-"+String(i).padStart(4,"0")})):spec.cuts.map(c=>({t:c.t0,i:Math.round(c.t0*fps),name:c.name}));
  for(const {t,i,name} of jobs){
    writeFileSync(join(folder,name+".png"),await composite(t,i));
    if(!full||i%24===0)console.log(t.toFixed(2)+"s "+name);
  }
}finally{await driver.close();}
if(full){
  const run=(args)=>execFileSync("ffmpeg",["-hide_banner","-loglevel","error","-y",...args],{stdio:"inherit"});
  const src=["-framerate","24","-i",join(folder,"frame-%04d.png"),"-an","-frames:v","288"];
  const master=join(folder,"xirang-smart-map-2880p-av1.mp4");
  run([...src,"-c:v","libsvtav1","-pix_fmt","yuv420p10le","-crf","40","-preset","7","-svtav1-params","tune=0:film-grain=8:film-grain-denoise=0:keyint=288","-movflags","+faststart",master]);
  run([...src,"-vf","scale=1920:1200:flags=lanczos","-c:v","libx264","-pix_fmt","yuv420p","-crf","22","-preset","medium","-movflags","+faststart",join(folder,"xirang-smart-map-1920p-h264.mp4")]);
  const input=join(folder,"frame-0107.png");
  execFileSync("magick",[input,"-resize","1440x900","-quality","89",join(folder,"poster.webp")],{stdio:"inherit"});
  run(["-i",input,"-vf","scale=1440:900:flags=lanczos","-frames:v","1","-c:v","libsvtav1","-pix_fmt","yuv420p10le","-crf","28",join(folder,"poster.avif")]);
  console.log("Encoded locally, not published.");
}
