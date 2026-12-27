const field = name => document.getElementById('perf-' + name)
const clock = time => new Date(time).toLocaleTimeString([], {hour:'2-digit', minute:'2-digit',hour12:false})
let samples = []

function bytes(n) {
  const units = ['B','KiB','MiB','GiB','TiB','PiB']
  let i = 0
  while (n >= 1024 && i < units.length - 1) { n /= 1024; i++ }
  return Number(n.toFixed(2)) + ' ' + units[i]
}

function service(name, ready) {
  const el = field(name)
  el.textContent = ready ? 'Ready' : 'Unavailable'
  el.className = ready ? 'healthy' : 'unhealthy'
}

function metric(name, value) {
  const el = field(name)
  const meter = el.nextElementSibling
  meter.hidden = value == null
  if (value == null) {
    el.textContent = 'Unavailable'
    meter.nextElementSibling.textContent = 'No reading'
    return
  }
  const usage = name === 'cpu' ? value : 100 * (value.Total - value.Available) / value.Total
  el.textContent = usage.toFixed(1) + '%'
  meter.value = usage
  meter.nextElementSibling.textContent = name === 'cpu'
    ? 'CPU utilization'
    : bytes(value.Available) + ' available of ' + bytes(value.Total)
}

function svgNode(parent, tag, attrs, label = '') {
  const node = document.createElementNS('http://www.w3.org/2000/svg', tag)
  for (const [key, value] of Object.entries(attrs)) node.setAttribute(key, value)
  node.textContent = label
  parent.append(node)
  return node
}

function chart(el, rows, series, suffix, zoom = false) {
  el.replaceChildren()
  const legend = document.createElement('div')
  legend.className = 'perf-legend'
  el.append(legend)
  const format = n => n == null ? 'Unavailable' : bytes(n) + suffix
  function describe(row) {
    legend.replaceChildren()
    for (const [name, read, color] of series) {
      const item = document.createElement('span')
      item.style.color = color
      item.textContent = name + ' ' + format(read(row))
      legend.append(item)
    }
    legend.append(clock(row.Time))
  }
  describe(rows.at(-1))
  const values = series.flatMap(([,read]) => rows.map(read)).filter(Number.isFinite)
  if (!series.some(([,read]) => rows.filter(row => Number.isFinite(read(row))).length >= 2)) {
    const note = document.createElement('p')
    note.textContent = values.length ? 'Waiting for the next sample…' : 'No readings in this period.'
    el.append(note)
    return
  }
  const width = el.clientWidth
  const left = 76, right = width - 4, bottom = 130
  const first = rows[0].Time, duration = rows.at(-1).Time - first
  const peak = Math.max(...values)
  const low = Math.min(...values)
  const padding = Math.max(1, peak * 0.025, (peak - low) * 0.1)
  const min = zoom ? Math.max(0, low - padding) : 0
  const max = peak + padding
  const x = row => left + (right - left) * (row.Time - first) / duration
  const y = n => bottom - (bottom - 8) * (n - min) / (max - min)
  const svg = svgNode(el, 'svg', {role:'img','aria-label':series.map(([name]) => name).join(' and ') + ' from ' + clock(first) + ' to ' + clock(first + duration)})
  for (const n of [min,(min+max)/2,max]) {
    svgNode(svg,'line',{x1:left,x2:right,y1:y(n),y2:y(n),stroke:'var(--line)'})
    svgNode(svg,'text',{x:0,y:y(n)+4,fill:'currentColor'},format(n))
  }
  const ticks = Math.min(width < 440 ? 2 : 5, Math.max(1, Math.round(duration/60000)))
  for (let i=0; i<=ticks; i++) {
    svgNode(svg,'text',{x:left+(right-left)*i/ticks,y:151,fill:'currentColor','text-anchor':i===ticks?'end':i?'middle':'start'},clock(first+duration*i/ticks))
  }
  for (const [,read,color] of series) {
    let path = '', previous
    for (const row of rows) {
      const value = read(row)
      if (value == null) { previous = null; continue }
      const gap = !previous || row.Time - previous.Time > 90000
      path += (gap ? 'M' : 'L') + x(row) + ' ' + y(value)
      if (gap || row === rows.at(-1)) svgNode(svg,'circle',{cx:x(row),cy:y(value),r:3,fill:color})
      previous = row
    }
    svgNode(svg,'path',{d:path,fill:'none',stroke:color,'stroke-width':2})
  }
  const cursor = svgNode(svg,'line',{y1:8,y2:bottom,stroke:'currentColor',visibility:'hidden'})
  svg.onpointermove = event => {
    const pos = event.clientX - svg.getBoundingClientRect().left
    const row = rows.reduce((a,b) => Math.abs(x(a)-pos)<Math.abs(x(b)-pos) ? a : b)
    cursor.setAttribute('visibility','visible')
    cursor.setAttribute('x1', x(row))
    cursor.setAttribute('x2', x(row))
    describe(row)
  }
  svg.onpointerleave = () => { cursor.setAttribute('visibility','hidden'); describe(rows.at(-1)) }
}

function draw() {
  if (!samples.length) return
  const cutoff = samples.at(-1).Time - Number(field('range').value)*60000
  const rows = samples.filter(s => s.Time >= cutoff)
  chart(field('network'),rows,[['Received',s=>s.Receive,'var(--accent)'],['Sent',s=>s.Send,'#8971ce']],'/s')
  chart(field('history'),rows,[['Available',s=>s.Memory?.Available,'var(--accent)']],'',true)
}

async function refresh() {
  let delay = 60000
  try {
    const response = await fetch('/admin/performance/data')
    if (response.redirected) { location.reload(); return }
    if (!response.ok) throw Error()
    const data = await response.json()
    service('web',true)
    service('db',data.Database)
    service('site',data.Published)
    samples = data.Samples
    const latest = samples.at(-1)
    if (!latest) {
      field('time').textContent = 'Collecting the first sample…'
      delay = 2000
      return
    }
    field('time').textContent = 'Sampled at ' + clock(latest.Time) + ' · Updates every minute'
    metric('cpu',latest.CPU)
    metric('memory',latest.Memory)
    metric('disk',latest.Disk)
    draw()
  } catch {
    field('time').textContent = 'Refresh failed. Readings may be stale. Retrying in one minute.'
    for (const name of ['web','db','site']) {
      field(name).className = ''
      field(name).textContent = 'Unknown'
    }
  } finally {
    setTimeout(refresh,delay)
  }
}

field('range').onchange = draw
window.addEventListener('resize',draw)
refresh()
