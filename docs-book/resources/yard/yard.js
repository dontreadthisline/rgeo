/* Each frame was evaluated by the project's Go packages. The browser draws only. */
(() => {
 const names=['市场','书亭','东街 8 号','东街'], colors=['#116659','#8d492d','#254988','#895d04']
 const ink='#193c3b', rust='#b3401b'
 const label=(x,y,s,size=14,fill=ink,anchor='middle')=>`<text x="${x}" y="${y}" fill="${fill}" font-size="${size}" text-anchor="${anchor}">${s}</text>`
 const circle=(x,y,r,c)=>`<circle cx="${x}" cy="${y}" r="${r}" fill="${c}" stroke="#f5f4ed" stroke-width="1.5"/>`
 for(const root of document.querySelectorAll('.yard')){
  const view=root.dataset.view, s2=view==='cells', admin=view==='admin'
  const x0=Number(root.dataset.x||0), r0=Number(root.dataset.r||100)
  const {Index,Cells,Frames}=window.yardData
  root.innerHTML=`<div class="legend"><span>${root.dataset.label}</span><label>半径 <select aria-label="检索半径（米）">${[15,40,100].map(r=>`<option value="${r}" ${r===r0?'selected':''}>${r} 米</option>`).join('')}</select></label></div>
  <svg role="img" aria-label="平面图，东西轴长 240 米。书亭在天井里，8 号门牌在市场东墙外，东街南北延伸。" viewBox="0 0 560 278"></svg>
  <label class="xline"><input type="range" min="-120" max="120" step="1" value="${x0}" aria-label="向东位移（米）"><output></output></label>
  <div class="controls">${[[0,'院心'],[4,'4 米'],[5,'5 米'],[19,'洞内'],[20,'洞边'],[60,'外墙'],[61,'墙外'],[84,'街心']].map(([x,l])=>`<button type="button" data-x="${x}">${l}</button>`).join('')}</div>
  <div class="note" aria-live="polite"></div><div class="metrics"></div>`
  const $=q=>root.querySelector(q), range=$('input')
  const render=()=>{
   const x=Number(range.value), r=Number($('select').value), f=Frames[x], row=f.R[r]
   const scale=s2 ? .63 : 1.86
   let map=''
   if(admin) map+='<path fill="#dce5f3" d="M-170 -80H0V80H-170Z"/><path fill="#f4ddc5" d="M0 -80H170V80H0Z"/>'
   if(s2) {
    const polygon=(k,c)=>`<polygon points="${Cells[k].map(([a,b])=>a+','+(-b)).join(' ')}" fill="${c}" fill-opacity=".09" stroke="${c}" stroke-width="1.8"/>`
    map+=row.Keys.map(k=>polygon(k,'#2e568e')).join('')+Index[0].map(k=>polygon(k,'#a16604')).join('')
    map+=`<circle cx="${x}" cy="0" r="${r+80}" stroke="#274e85" stroke-width="2" stroke-dasharray="5 5" fill="none"/>`
   }
   map+='<path fill-rule="evenodd" d="M-60 -54H60V54H-60Z M-20 -30H20V30H-20Z" stroke="#116659" fill="#cae3d9"/>'
   map+='<path d="M84 -120V120" stroke="#af8a49" stroke-width="3"/><path d="M-120 0H120" stroke="#57746b" stroke-dasharray="3 3" stroke-width=".65"/>'
   if(admin)map+='<path d="M0 -90V90" stroke="#415b9f" stroke-dasharray="4 2"/>'
   map+=`<circle cx="${x}" cy="0" r="${r}" fill="none" stroke="${rust}" stroke-width="${1.5/scale}" stroke-dasharray="4 3"/>`
   map+=circle(-6,0,3,colors[1])+circle(68,0,3,colors[2])+[-120,-40,40,120].map(y=>circle(84,y,2.6,colors[3])).join('')
   if(!s2) {
    map+=label(-40,-34,'市场',10,colors[0])+label(-5,-11,'书亭',10,colors[1])+label(73,-11,'8 号',10,colors[2])+label(101,28,'东街',11,colors[3])
    map+=label(0,22,'天井',10)
    if(admin)map+=label(-95,-50,'西区',10)+label(95,-50,'东区',10)
    else map+=label(-105,5,'西',9)+label(111,5,'东',9)
    if(view==='ray')map+=`<path d="M${x} 0H136" stroke="${rust}" stroke-width="1.25"/>`+[-60,-20,20,60].filter(v=>v>x).map(v=>circle(v,0,2.8,rust)).join('')
   }
   map+=circle(x,0,5/scale,rust)+`<path d="M${x} -8v-9" stroke="${rust}" stroke-width="${2/scale}"/>`
   $('svg').innerHTML=`<g transform="translate(280 133) scale(${scale})">${map}</g>`+label(280,271,s2?'蓝格 · 检索覆盖　赭格 · 市场覆盖　红圈 · 精筛':'−120 m　　　　　　　　　0　　　　　　　　　+120 m',15)
   $('output').textContent='x = '+x+' m'
   root.querySelectorAll('button').forEach(b=>b.setAttribute('aria-pressed',Number(b.dataset.x)===x))
   const first=row.Order[0], hits=row.Hits.reduce((a,b)=>a+b), count=row.Hits.filter(Boolean).length
   $('.note').textContent=`${f.Inside?'市场内（含边）':'市场外'}，距市场 ${f.D[0]} 米。首位为${names[first]||'行政兜底'}，置信等级 ${row.Confidence}。`
   if(admin)$('.note').textContent+=' 图示区界按西区较小处理，查询点归'+(x<=0?'西区':'东区')+'。'
   if(view==='ray')$('.note').textContent+=([-60,-20,20,60].includes(x)?' 在边上，直接返回真。':' 向东穿过 '+[-60,-20,20,60].filter(v=>v>x).length+' 条边。')
   let panels=''
   if(s2||view==='flow') panels+='<div class="flow">'+[['前缀',row.Keys.length],['索引行',hits],['去重',count],['精筛',row.Order.length]].map(([k,v])=>`<span><strong>${v}</strong>${k}</span>`).join('')+'</div>'
   if(s2)panels+=`<details open><summary>检索前缀 · L${Math.min(...row.Keys.map(k=>k.length))-1} 至 L${Math.max(...row.Keys.map(k=>k.length))-1}</summary><div class="pairs">${row.Keys.map(k=>'<span>'+k+'</span>').join('')}</div></details><details><summary>入库键 · 市场、书亭、门牌、街道</summary>${Index.flat().map(k=>'<div style="overflow-wrap:anywhere;font-family:monospace">'+k+'</div>').join('')}</details>`
   else if(!['plain','ray','admin'].includes(view))panels+='<div class="ledger"><div class="line"><b>对象</b><b>命中行</b><b>米</b><b>得分</b></div>'+[...row.Order,...[0,1,2,3].filter(i=>!row.Order.includes(i))].map(i=>`<div class="line ${row.Order.includes(i)?'':'muted'}"><span>${names[i]}</span><span>${row.Hits[i]}</span><span>${f.D[i]}</span><span style="--w:${row.Order.includes(i)?50*f.S[i]:0}%">${row.Order.includes(i)?f.S[i].toFixed(4):(row.Hits[i]?'超出半径':'未命中')}</span></div>`).join('')+'</div>'
   $('.metrics').innerHTML=panels
  }
  root.addEventListener('input',render)
  root.addEventListener('click',e=>{if(e.target.matches('button[data-x]')){range.value=e.target.dataset.x;render()}})
  render()
 }
})()
