// Run from the project root with Node and Inkscape. All ICO entries are PNG.
// Emit a single .rsrc COFF section with AMD64 ADDR32NB relocations for Go.
import fs from 'node:fs'
import {execFileSync} from 'node:child_process'
const read=f=>fs.readFileSync(f,'utf8'),write=fs.writeFileSync
const mark=read('web/mark.svg')
const svg=mark.replace('<path stroke=', '<rect x="1" y="1" width="98" height="98" rx="25" fill="url(#tile)" stroke="#48444e" stroke-width="1.5"/><defs><linearGradient id="tile" x2=".4" y2="1"><stop stop-color="#3d393f"/><stop offset="1" stop-color="#18161c"/></linearGradient></defs><g transform="translate(10 10) scale(.8)"><path stroke=').replace('</svg>','</g></svg>')
write('brand/MorphWheels.svg',svg)
write('brand/MorphWheels-Mark.svg',mark)
const sizes=[16,20,24,32,40,48,64,96,128,256,512,1024]
const icons=sizes.map(n=>{
 const file='brand/MorphWheels-'+n+'.png'
 execFileSync('inkscape',['--pipe','--export-type=png','-w',String(n),'-o',file],{input:n<=24?mark.replace('width="9"','width="10"'):svg})
 return fs.readFileSync(file)
}).slice(0,-2)
const cat=Buffer.concat, word=n=>{let b=Buffer.alloc(2);b.writeUInt16LE(n);return b},d=n=>{let b=Buffer.alloc(4);b.writeUInt32LE(n);return b}
const head=cat([word(0),word(1),word(icons.length)])
const entries=icons.map((buf,i)=>cat([Buffer.from([sizes[i]&255,sizes[i]&255,0,0]),word(1),word(32),d(buf.length)]))
let pos=head.length+16*icons.length
write('brand/MorphWheels.ico',cat([head,...entries.map((e,i)=>{const offset=pos;pos+=icons[i].length;return cat([e,d(offset)])}),...icons]))
const group=cat([head,...entries.map((e,i)=>cat([e,word(i+1)]))])
const tree={3:Object.fromEntries(icons.map((b,i)=>[i+1,{1033:b}])),14:{101:{1033:group}}}
const parts=[],refs=[],leaves=[]
pos=0
function dir(node){
 const base=pos,keys=Object.keys(node)
 const rec=Buffer.alloc(16+8*keys.length);rec.writeUInt16LE(keys.length,14);parts.push(rec);pos+=rec.length
 keys.forEach((k,i)=>{
  const off=16+i*8
  rec.writeUInt32LE(Number(k),off)
  if(Buffer.isBuffer(node[k]))leaves.push({rec,off:off+4,buf:node[k]})
  else rec.writeUInt32LE(0x80000000+dir(node[k]),off+4)
 })
 return base
}
dir(tree)
let ptr=pos+leaves.length*16
for(const {rec,off,buf} of leaves){
 rec.writeUInt32LE(pos,off)
 refs.push(cat([d(pos),d(0),word(3)]));parts.push(cat([d(ptr),d(buf.length),d(0),d(0)]));pos+=16;ptr+=(buf.length+3)&~3
}
for(const {buf} of leaves)parts.push(buf,Buffer.alloc((-buf.length)&3))
const section=cat(parts),rel=cat(refs),id=Buffer.from('.rsrc\0\0\0')
const hdr=cat([word(0x8664),word(1),d(0),d(60+section.length+rel.length),d(1),d(0)])
const sh=cat([id,d(0),d(0),d(section.length),d(60),d(60+section.length),d(0),word(refs.length),word(0),d(0x40300040)])
const symbol=cat([id,d(0),word(1),word(0),Buffer.from([3,0])])
for(const prefix of ['','cmd/client/'])write(prefix+'icon_windows_amd64.syso',cat([hdr,sh,section,rel,symbol,d(4)]))
