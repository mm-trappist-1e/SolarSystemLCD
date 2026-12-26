import {bodies,prepare,angles,wrap, pos,dateAt,diameter,F,brightness} from './model.mjs';
import assert from 'node:assert/strict';
const dt=.01;
assert.equal(diameter(4879,true),9);assert.equal(diameter(139820,true),16);assert.equal(diameter(4879,false),13);assert.equal(diameter(139820,false),26);assert.equal(F(0),0);assert.equal(F(1),1);assert.equal(brightness(180,360,1),.5);
for(const key of ['standard','extended']){
 const m=prepare(key);console.log('\n'+key, 'start',dateAt(m,-m.cycle).toISOString(),'end',dateAt(m,-.000001).toISOString(),'cycle',m.cycle);
 console.log('body   min angular speed(rad/s)  max rel angular speed change(%)   max scalar screen speed delta ellipse/circle(px/frame)  seam angle error(rad)');
 for(let i=0;i<9;i++){
  const p=bodies[i],D=m.ds[i];let min=Infinity,rel=0,pix=[0,0];
  for(let n=0;n<Math.ceil(D/dt);n++){
   const t=-D+n*dt,x=angles(m,i,t),y=angles(m,i,t+dt<0?t+dt:-1e-9),step=Math.min(dt,-t-1e-9);if(step<=0)continue;
   const wa=wrap(y.a-x.a)/step,wb=wrap(y.b-x.b)/step;
   min=Math.min(min,wb);rel=Math.max(rel,Math.abs(wb-wa)/Math.abs(wa));
   for(const ell of [true,false]){
    const A=pos(p,x.a,ell&&i<8),B=pos(p,y.a,ell&&i<8),C=pos(p,x.b,ell&&i<8),E=pos(p,y.b,ell&&i<8);
    const j=ell?0:1;pix[j]=Math.max(pix[j],Math.abs(Math.hypot(E[0]-C[0],E[1]-C[1])-Math.hypot(B[0]-A[0],B[1]-A[1]))/step/30);
   }
  }
  const seam=Math.abs(wrap(angles(m,i,-1e-7).b-angles(m,i,0).b));
  console.log(p.name,min.toFixed(6),(100*rel).toFixed(3),pix.map(v=>v.toFixed(5)).join("/"),seam.toExponential(2));
  assert(min>0,`${key} ${p.name} reverse`);assert(seam<2e-6,`${key} ${p.name} seam`);
 }
}
console.log('\nBasic geometry, seam position and sampled forward motion checks passed. Thresholds reported, not asserted.');
