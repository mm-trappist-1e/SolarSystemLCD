// Reference of the last accepted in-chat preview. Not the existing Windows renderer.
export const TAU=2*Math.PI, RAD=Math.PI/180, DAY=86400000, J2000=Date.UTC(2000,0,1,12), DAYS_PER_SECOND=87.9691, Q=DAYS_PER_SECOND/36525;
export const rows=[
["水星",4879,.20563593,77.4578,.20563661,.00002123,252.25166724,149472.67486623,77.45771895,.15940013,0,0,0,0],
["金星",12104,.00677672,131.6025,.00676399,-.00005107,181.97970850,58517.81560260,131.76755713,.05679648,0,0,0,0],
["地球",12742,.01671123,102.9377,.01673163,-.00003661,100.46691572,35999.37306329,102.93005885,.31795260,0,0,0,0],
["火星",6779,.0933941,-23.9436,.09336511,.00009149,-4.56813164,19140.29934243,-23.91744784,.45223625,0,0,0,0],
["木星",139820,.04838624,14.7285,.04853590,.00018026,34.33479152,3034.90371757,14.27495244,.18199196,-.00012452,.06064060,-.35635438,38.35125],
["土星",116460,.05386179,92.5989,.05550825,-.00032044,50.07571329,1222.11494724,92.86136063,.54179478,.00025899,-.13434469,.87320147,38.35125],
["天王星",50724,.04725744,170.9543,.04685740,-.00001550,314.20276625,428.49512595,172.43404441,.09266985,.00058331,-.97731848,.17689245,7.67025],
["海王星",49244,.00859048,44.9648,.00895439,.00000818,304.22289287,218.46515314,46.68158724,.01009938,-.00041348,.68346318,-.10162547,7.67025],
["冥王星",2377,0,0,.24885238,.00006016,238.96535011,145.18042903,224.09702598,-.00968827,-.01262724,0,0,0]];
export const bodies=rows.map((r,i)=>{const [name,km,e,p,e0,ed,L,Ld,P,Pd,b,c,s,f]=r;return {name,km,e,p:p*RAD,e0,ed,L,Ld,P,Pd,b,c,s,f:f*RAD,R:i===8?254:27*(i+1),i};});
// Exact numeric constants from full preview, not rounded historical date labels.
export const models={standard:{st:0,cycle:2072.837941911802,ds:[35,35,35,35,45,35,80,85,55]},extended:{st:-49.988980150581796,cycle:22617.80834913434,ds:[15,15,15,15,195,50,355,175,375]}};
export const wrap=x=>Math.atan2(Math.sin(x),Math.cos(x));
export function elements(p,T){return [(p.L+p.Ld*T-p.P-p.Pd*T+p.b*T*T+p.c*Math.cos(p.f*T)+p.s*Math.sin(p.f*T))*RAD,p.e0+p.ed*T,(p.P+p.Pd*T)*RAD];}
function anomaly(M,e){const m=wrap(M);let E=m;for(let i=0;i<10;i++)E-=(E-e*Math.sin(E)-m)/(1-e*Math.cos(E));return E;}
export function solve([M,e,P]){const E=anomaly(M,e);return P+Math.atan2(Math.sqrt(1-e*e)*Math.sin(E),Math.cos(E)-e);}
export function av(p,T){const [M,e,P]=elements(p,T),E=anomaly(M,e),md=(p.Ld-p.Pd+2*p.b*T-p.c*p.f*Math.sin(p.f*T)+p.s*p.f*Math.cos(p.f*T))*RAD*Q,ed=p.ed*Q;const Ed=(md+ed*Math.sin(E))/(1-e*Math.cos(E)),X=Math.cos(E)-e,Y=Math.sqrt(1-e*e)*Math.sin(E),Xd=-Math.sin(E)*Ed-ed,Yd=Math.sqrt(1-e*e)*Math.cos(E)*Ed-e*ed/Math.sqrt(1-e*e)*Math.sin(E);return [P+Math.atan2(Y,X),p.Pd*RAD*Q+(X*Yd-Y*Xd)/(X*X+Y*Y)];}
const acc=(p,T)=>(av(p,T+.001*Q)[1]-av(p,T-.001*Q)[1])/.002;
export function F(u){u=Math.max(0,Math.min(1,u));const r=.2,H=x=>x*x*x-.5*x*x*x*x;return u<r?r*H(u/r)/(1-r):u>1-r?1-r*H((1-u)/r)/(1-r):(u-r/2)/(1-r);}
export function prepare(key){const m=models[key],startT=m.st,endT=startT+m.cycle*Q;const ends=bodies.map((p,i)=>{const a=av(p,startT),b=av(p,endT);return {D:m.ds[i],offset:TAU*Math.round((elements(p,endT)[0]-elements(p,startT)[0])/TAU),delta:wrap(a[0]-b[0]),dw:a[1]-b[1],da:acc(p,startT)-acc(p,endT)};});return {...m,startT,endT,ends};}
// t is real seconds relative to reset; negative=old cycle, positive=new cycle.
export function angles(m,i,t){const p=bodies[i],T=(t<0?m.endT:m.startT)+t*Q,a=solve(elements(p,T)),e=m.ends[i];if(t>=0||t<-e.D)return {a,b:a,active:false};const D=e.D,u=(t+D)/D,w=F(u);if(i<4){const v=elements(p,T),z=elements(p,m.startT+t*Q);z[0]+=e.offset;return {a,b:solve(v.map((x,j)=>x+(z[j]-x)*w)),active:true};}const h1=-4*u**3+7*u**4-3*u**5,h2=.5*(u**3-2*u**4+u**5);return {a,b:a+e.delta*w+D*e.dw*h1+D*D*e.da*h2,active:true};}
export function diameter(km,ell){const m=ell?9:13,M=ell?16:26;return m+(M-m)*Math.log(km/4879)/Math.log(139820/4879);}
export function pos(p,a,ell,center=270){const e=ell?p.e:0,R=p.R*(1-e*e)/(1+e*Math.cos(a-p.p));return [center+R*Math.cos(a),center-R*Math.sin(a)];}
export function brightness(delta,L,k){if(L<=0||delta>=L)return 0;const u=Math.max(0,delta/L);return Math.max(0,1-u*u*(3-2*u))**k;}
export function dateAt(m,t){return new Date(J2000+((t<0?m.endT:m.startT)+t*Q)*36525*DAY);}
export function currentOffset(m,now=Date.now()){const phase=(now-J2000)/DAY/DAYS_PER_SECOND-m.st/Q;return ((phase%m.cycle)+m.cycle)%m.cycle-m.cycle;}
