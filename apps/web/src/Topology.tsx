import {useState} from "react";
import {Computer, Network, Search, RefreshCw} from "lucide-react";

type Device={id:string;hostname:string;mac_address?:string|null;hardware_uuid?:string|null;serial_number:string;manufacturer:string;model:string;department_id?:string|null;last_seen?:string|null};
type Department={id:string;name:string};
type Props={hosts:Device[];departments:Department[];canReadDepartments:boolean;syncError:string;lastSync:string|null;refresh:()=>void};
function presence(h:Device,now:number){
 const t=Date.parse(h.last_seen||"");
 if(!Number.isFinite(t)||t>now)return "Unknown";
 return now-t<=15*60*1000?"Recently seen":"Not recently seen";
}
export function Topology(p:Props){
 const [query,setQuery]=useState(""),[department,setDepartment]=useState(""),[status,setStatus]=useState(""),[expanded,setExpanded]=useState<string[]>([]),[selected,setSelected]=useState<string|null>(null),[zoom,setZoom]=useState(100);
 const now=Date.now();
 const label=(id?:string|null)=>!id?"Unassigned":p.departments.find(d=>d.id===id)?.name||(p.canReadDepartments?"Unknown department":"Assigned department");
 const matches=p.hosts.filter(h=>(!department||(h.department_id||"__none")===department)&&(!status||presence(h,now)===status)&&[h.hostname,h.mac_address,h.serial_number,h.manufacturer,h.model,label(h.department_id)].some(v=>(v||"").toLowerCase().includes(query.trim().toLowerCase())));
 const groups=new Map<string,Device[]>();
 for(const h of matches){const k=h.department_id||"__none";groups.set(k,[...(groups.get(k)||[]),h])}
 const chosen=matches.find(h=>h.id===selected);
 const statuses=["Recently seen","Not recently seen","Unknown"];
 const options=Array.from(new Set(p.hosts.map(h=>h.department_id||"__none")));
 return <div className="topologyPage">
 <section className="topologyIntro panel"><div className="topologyIcon"><Network size={27}/></div><div><h2>Device topology</h2><p>Explore registered computers by department. Connections represent inventory membership, not discovered physical network links.</p><small>{p.syncError?"Refresh error — showing last available inventory":p.lastSync?"Last synchronized "+p.lastSync:"Inventory synchronization pending"}</small></div><button className="secondary" onClick={p.refresh}><RefreshCw size={15}/> Refresh</button></section>
 <div className="topologyMetrics">{[["Registered computers",p.hosts.length],["Department branches",options.length],...statuses.map(v=>[v,p.hosts.filter(h=>presence(h,now)===v).length] as const)].map(([name,count])=><article key={name} className="panel"><small>{name}</small><strong>{p.lastSync||p.hosts.length?count:"—"}</strong></article>)}</div>
 <section className="panel topologyWorkspace"><div className="topologyToolbar"><label><Search size={16}/><input aria-label="Search computers" placeholder="Search computers..." value={query} onChange={e=>setQuery(e.target.value)}/></label><select aria-label="Department filter" value={department} onChange={e=>setDepartment(e.target.value)}><option value="">All departments</option>{options.map(k=><option key={k} value={k}>{label(k==="__none"?null:k)}</option>)}</select><select aria-label="Last seen filter" value={status} onChange={e=>setStatus(e.target.value)}><option value="">All last-seen states</option>{statuses.map(v=><option key={v}>{v}</option>)}</select><button className="secondary" onClick={()=>setZoom(z=>Math.max(60,z-10))} disabled={zoom<=60}>−</button><button className="secondary" onClick={()=>setZoom(100)}>{zoom}%</button><button className="secondary" onClick={()=>setZoom(z=>Math.min(160,z+10))} disabled={zoom>=160}>+</button><button className="secondary" onClick={()=>setExpanded(Array.from(groups.keys()))}>Expand all</button><button className="secondary" onClick={()=>setExpanded([])}>Collapse all</button></div>
 <p className="topologyHint">{matches.length} of {p.hosts.length} computers · Recently seen means a recorded contact within 15 minutes, not verified online status.</p>
 <div className="topologyCanvas"><div className="topologyTree" style={{zoom:zoom/100}}><div className="topologyRoot"><img src="/reforge-logo.svg" alt=""/>ReForge <small>{matches.length} computers</small></div><div className="topologyBranches">{Array.from(groups.entries()).map(([k,devices])=><div className="topologyBranch" key={k}><button className="topologyGroup" aria-expanded={expanded.includes(k)||!!query.trim()} onClick={()=>setExpanded(v=>v.includes(k)?v.filter(x=>x!==k):[...v,k])}><Network size={18}/><span><b>{label(k==="__none"?null:k)}</b><small>{devices.length} computers</small></span><span>{expanded.includes(k)||query.trim()?"−":"+"}</span></button>{(expanded.includes(k)||query.trim())&&<div className="topologyLeaves">{devices.map(h=><button key={h.id} className={"topologyDevice "+(selected===h.id?"selected":"")} onClick={()=>setSelected(h.id)}><Computer size={17}/><span><b>{h.hostname||"Unnamed computer"}</b><small>{presence(h,now)}</small></span><i className={presence(h,now)==="Recently seen"?"recent":""}/></button>)}</div>}</div>)}</div></div>{!matches.length&&<p>No registered computers match these filters.</p>}</div>
 {chosen&&<div className="topologyDetails"><h3>{chosen.hostname||"Unnamed computer"}</h3><button className="secondary" onClick={()=>setSelected(null)}>Close details</button><dl>{[["Department",label(chosen.department_id)],["MAC address",chosen.mac_address],["Hardware UUID",chosen.hardware_uuid],["Serial number",chosen.serial_number],["Manufacturer",chosen.manufacturer],["Model",chosen.model],["Last recorded contact",chosen.last_seen]].map(([k,v])=><div key={k}><dt>{k}</dt><dd>{v||"Not recorded"}</dd></div>)}</dl></div>}
 </section></div>
}
