<template>
  <div class="files-page" :class="{ 'files-embedded': embedded }">
    <div v-if="!embedded" class="page-head files-head">
      <div>
        <h1>电脑文件</h1>
        <p>按资源管理器的方式浏览本机文件夹。可以上传文件和文件夹，下载，并预览图片、PDF、文本和 Office 文档。</p>
      </div>
      <button class="btn ghost" :disabled="loading" @click="reload">刷新</button>
    </div>
    <div v-if="error" class="alert-strip"><Icon name="alert" /> {{ error }}</div>
    <div v-if="notice" class="exp-toast">
      <span>{{ notice }}</span>
      <button type="button" aria-label="关闭提示" @click="showNotice('')">×</button>
    </div>
    <div v-if="!enabled" class="card card-pad">{{ reason || '电脑文件夹已关闭' }}</div>
      <div v-else class="card exp" @dragenter.prevent="onDragEnter" @dragover.prevent="onDragOver" @dragleave="onDragLeave" @drop.prevent="onDrop">
      <div class="exp-toolbar">
        <button class="exp-icon" type="button" title="返回" :disabled="historyAt <= 0" @click="back">←</button>
        <button class="exp-icon" type="button" title="前进" :disabled="historyAt >= history.length - 1" @click="forward">→</button>
        <button class="exp-icon" type="button" title="向上" :disabled="computer" @click="up">↑</button>
        <button v-if="embedded" class="exp-refresh" type="button" :disabled="loading" @click="reload">刷新</button>
        <button class="exp-icon" type="button" title="输入路径" @click="startEdit">/</button>
        <div class="exp-address" @dblclick="startEdit">
          <input v-if="editing" ref="pathInput" v-model="pathDraft" aria-label="路径" @keydown.enter.prevent="commitPath" @keydown.esc.prevent="editing = false" @blur="commitPath" />
          <div v-else class="exp-crumbs">
            <template v-for="(crumb, index) in crumbs" :key="crumb.path + index">
              <i v-if="index">›</i>
              <button type="button" @click.stop="navigate(crumb.path)">{{ crumb.name }}</button>
            </template>
          </div>
        </div>
        <input v-model="keyword" class="search exp-search" placeholder="筛选当前文件夹" />
      </div>
      <div class="exp-commands">
        <button class="btn ghost" type="button" :disabled="!canWrite || !inFolder" @click="startMkdir">新建文件夹</button>
        <button class="btn ghost" type="button" :disabled="!canWrite || !inFolder" @click="pickFiles">上传文件</button>
        <button class="btn ghost" type="button" :disabled="!canWrite || !inFolder" @click="pickFolder">上传文件夹</button>
        <button class="btn ghost" type="button" :disabled="!selectedRows.length" @click="downloadSelected">下载</button>
        <button class="btn ghost" type="button" :disabled="!canRename" @click="startRename">重命名</button>
        <button class="btn ghost" type="button" :disabled="!canRemove" @click="removeSelected">删除</button>
        <label class="exp-check"><input v-model="showHidden" type="checkbox" @change="onHidden" /> 显示隐藏项</label>
      </div>
      <div v-if="upload.active" class="exp-progress">
        <span class="exp-progress-pct">{{ uploadPercent }}</span>
        <i><b :style="{ width: uploadPercent }"></b></i>
        <span v-if="upload.totalBytes">{{ bytes(upload.sent) }} / {{ bytes(upload.totalBytes) }}</span>
        <span v-else>正在上传 {{ upload.done }}/{{ upload.total }}</span>
        <span>{{ upload.speed ? bytes(upload.speed) + '/s' : '正在计算速度' }}</span>
        <span>{{ remainText }}</span>
        <span>{{ elapsedText }}</span>
        <span class="exp-progress-name">{{ upload.label }}</span>
      </div>
      <div class="exp-body">
        <aside class="exp-nav-pane">
          <div class="exp-nav-label">快速访问</div>
          <button v-for="place in places" :key="place.id + place.path" type="button" class="exp-place" :class="{ on: place.path === path && (place.path !== '' || computer) }" @click="navigate(place.path)">
            <i class="exp-glyph" :class="place.kind === 'computer' ? 'drive' : 'folder'"></i>
            <span>{{ place.name }}</span>
          </button>
          <div class="exp-nav-label">此电脑</div>
          <FolderBranch :items="drives" :current="path" :depth="0" :expanded="expanded" :kids="treeKids" @open="navigate" @toggle="toggleTree" />
        </aside>
        <section class="exp-main" style="display:flex;flex-direction:column;min-width:0;min-height:0">
          <div ref="listEl" class="exp-list" tabindex="0" @contextmenu.prevent="onBlankMenu">
            <table>
              <thead>
                <tr>
                  <th><button type="button" class="sort-th" :class="{ on: sortKey === 'name' }" @click="sortBy('name')">名称{{ mark('name') }}</button></th>
                  <th style="width:180px"><button type="button" class="sort-th" :class="{ on: sortKey === 'date' }" @click="sortBy('date')">修改日期{{ mark('date') }}</button></th>
                  <th style="width:140px"><button type="button" class="sort-th" :class="{ on: sortKey === 'type' }" @click="sortBy('type')">类型{{ mark('type') }}</button></th>
                  <th style="width:110px"><button type="button" class="sort-th" :class="{ on: sortKey === 'size' }" @click="sortBy('size')">大小{{ mark('size') }}</button></th>
                </tr>
              </thead>
              <tbody>
                <tr
                  v-for="item in visibleItems"
                  :key="item.path"
                  :class="{ on: selected.includes(item.path), drop: dragging && dropPath === item.path && item.dir }"
                  @click="selectRow(item, $event)"
                  @dblclick="openItem(item)"
                  @contextmenu.stop.prevent="onItemMenu(item, $event)"
                  @dragover.stop.prevent="onDragOver($event, item)"
                >
                  <td><div class="exp-name"><i class="exp-glyph" :class="glyph(item)"></i><b>{{ item.name }}</b></div></td>
                  <td>{{ when(item.modTime) }}</td>
                  <td>{{ typeLabel(item) }}</td>
                  <td>{{ item.dir ? '' : bytes(item.size) }}</td>
                </tr>
                <tr v-if="!visibleItems.length"><td colspan="4" class="exp-empty">{{ emptyText }}</td></tr>
              </tbody>
            </table>
            <div v-if="dragging" class="exp-drop">松开以上传到{{ dropLabel }}</div>
          </div>
          <div class="exp-status">
            <span>{{ visibleItems.length }} 个项目<span v-if="truncated">，只显示前 5000 项</span></span>
            <span v-if="selectedRows.length">已选择 {{ selectedRows.length }} 项<span v-if="selectedBytes">，{{ bytes(selectedBytes) }}</span></span>
          </div>
        </section>
      </div>
    </div>
    <input ref="fileInput" type="file" multiple hidden @change="onPick(false, $event)" />
    <input ref="dirInput" type="file" multiple webkitdirectory directory hidden @change="onPick(true, $event)" />
    <div v-if="menu" class="exp-menu" :style="{ left: menu.x + 'px', top: menu.y + 'px' }" @click.stop @contextmenu.prevent>
      <button type="button" :disabled="menu.blank || selectedRows.length !== 1" @click="openSelected">打开</button>
      <button type="button" :disabled="!selectedRows.length" @click="downloadSelected">下载</button>
      <button type="button" :disabled="!canWrite || !inFolder" @click="startMkdir">新建文件夹</button>
      <button type="button" :disabled="!canRename" @click="startRename">重命名</button>
      <button type="button" class="danger" :disabled="!canRemove" @click="removeSelected">删除</button>
    </div>
    <div v-if="dialog" class="modal-mask" @click.self="dialog = null">
      <form class="modal stack" @submit.prevent="saveDialog">
        <h3>{{ dialog.title }}</h3>
        <label class="field"><span>名称</span><input ref="nameInput" v-model="dialog.value" class="text" /></label>
        <div class="head-actions">
          <button class="btn ghost" type="button" @click="dialog = null">取消</button>
          <button class="btn primary">确定</button>
        </div>
      </form>
    </div>
    <div v-if="preview.open" class="exp-preview" @click.self="closePreview">
      <div class="exp-preview-panel" :class="preview.kind" role="dialog" aria-modal="true" :aria-label="preview.name || '预览'">
        <div class="exp-preview-head">
          <h2>{{ preview.name || '预览' }}</h2>
          <span class="grow"></span>
          <button class="btn ghost" type="button" @click="downloadPath(preview.path, preview.name)">下载</button>
          <button class="exp-icon" type="button" aria-label="关闭" @click="closePreview">×</button>
        </div>
        <div class="exp-preview-body">
          <p v-if="preview.loading" class="exp-empty">正在读取…</p>
          <p v-else-if="preview.error" class="exp-empty">{{ preview.error }}</p>
          <img v-else-if="preview.kind === 'image' && preview.url" :src="preview.url" :alt="preview.name" />
          <iframe v-else-if="preview.kind === 'pdf' && preview.url" :src="preview.url" :title="preview.name"></iframe>
          <div v-else-if="preview.kind === 'csv' || activeSheet" class="exp-table-wrap">
            <div v-if="preview.sheets && preview.sheets.length > 1" class="seg" style="margin-bottom:10px">
              <button v-for="(sheet, index) in preview.sheets" :key="sheet.name" type="button" :class="{ on: sheetAt === index }" @click="sheetAt = index">{{ sheet.name }}</button>
            </div>
            <table>
              <tbody>
                <tr v-for="(row, index) in tableRows" :key="index">
                  <td v-for="(cell, col) in row" :key="col"><b v-if="index === 0">{{ cell }}</b><template v-else>{{ cell }}</template></td>
                </tr>
              </tbody>
            </table>
            <p v-if="preview.truncated || activeSheet?.truncated" class="demo-note">只显示前面一部分。</p>
          </div>
          <div v-else-if="preview.kind === 'slides'" class="exp-slides">
            <article v-for="(slide, index) in preview.slides || []" :key="index" class="exp-slide">
              <b>第 {{ index + 1 }} 页 · {{ slide.title }}</b>
              <p>{{ slide.text }}</p>
            </article>
            <p v-if="!(preview.slides || []).length" class="exp-empty">{{ preview.message || '没有可预览的内容' }}</p>
          </div>
          <div v-else-if="preview.kind === 'document'" class="exp-doc">
            <p v-for="(para, index) in paragraphs" :key="index">{{ para }}</p>
            <p v-if="!paragraphs.length">{{ preview.message || '没有可预览的文字' }}</p>
          </div>
          <pre v-else-if="preview.kind === 'text'" class="exp-pre">{{ preview.text }}</pre>
          <p v-else class="exp-empty">{{ preview.message || '这个文件不能在页面上预览，可以下载后打开。' }}</p>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import FolderBranch from '../components/FolderBranch.vue'
import Icon from '../components/Icon.vue'
import { api, download, fetchBlob } from '../api'
import { bytes, clock, formatElapsed, formatRemain, isDemo, nextUploadPace } from '../format'
import { can } from '../session'

const props = defineProps({
  apiBase: { type: String, default: '/api/files' },
  writePerm: { type: String, default: 'files.write' },
  embedded: { type: Boolean, default: false },
  initialPath: { type: String, default: '' },
})

function filesAPI(suffix) {
  return props.apiBase + suffix
}

const places = ref([])
const drives = ref([])
const enabled = ref(true)
const reason = ref('')
const maxUpload = ref(2 * 1024 * 1024 * 1024)
const path = ref('')
const parent = ref('')
const computer = ref(true)
const crumbs = ref([{ name: '此电脑', path: '' }])
const items = ref([])
const truncated = ref(false)
const loading = ref(false)
const error = ref('')
const notice = ref('')
const keyword = ref('')
const showHidden = ref(localStorage.getItem('nwatch_files_hidden') === '1')
const sortKey = ref('name')
const sortAsc = ref(true)
const selected = ref([])
const anchor = ref('')
const history = ref([''])
const historyAt = ref(0)
const editing = ref(false)
const pathDraft = ref('')
const pathInput = ref(null)
const expanded = ref({})
const treeKids = ref({})
const menu = ref(null)
const dialog = ref(null)
const nameInput = ref(null)
const preview = ref({ open: false })
const sheetAt = ref(0)
const dragging = ref(false)
const dropPath = ref('')
const upload = ref({ active: false, done: 0, total: 0, sent: 0, totalBytes: 0, label: '', speed: 0, eta: null, elapsed: 0 })
let uploadSamples = []
let uploadStarted = 0
let paceTimer = 0
const fileInput = ref(null)
const dirInput = ref(null)
let blobUrl = ''
let dragDepth = 0

const canWrite = computed(() => enabled.value && can(props.writePerm))
const inFolder = computed(() => !computer.value && !!path.value)
const visibleItems = computed(() => {
  const q = keyword.value.trim().toLowerCase()
  const rows = items.value.filter((item) => !q || item.name.toLowerCase().includes(q))
  const dir = sortAsc.value ? 1 : -1
  return [...rows].sort((a, b) => {
    if (!!a.dir !== !!b.dir) return a.dir ? -1 : 1
    let cmp = 0
    if (sortKey.value === 'size') cmp = (a.size || 0) - (b.size || 0)
    else if (sortKey.value === 'date') cmp = new Date(a.modTime).getTime() - new Date(b.modTime).getTime()
    else if (sortKey.value === 'type') cmp = typeLabel(a).localeCompare(typeLabel(b), 'zh')
    else cmp = a.name.localeCompare(b.name, 'zh')
    return cmp * dir || a.name.localeCompare(b.name, 'zh')
  })
})
const selectedRows = computed(() => {
  const set = new Set(selected.value)
  return visibleItems.value.filter((item) => set.has(item.path))
})
const selectedBytes = computed(() => selectedRows.value.reduce((sum, item) => sum + (item.dir ? 0 : Number(item.size) || 0), 0))
const canRename = computed(() => canWrite.value && selectedRows.value.length === 1 && selectedRows.value[0].kind !== 'drive')
const canRemove = computed(() => canWrite.value && selectedRows.value.length > 0 && selectedRows.value.every((item) => item.kind !== 'drive'))
const emptyText = computed(() => (keyword.value.trim() ? '没有匹配的名称' : loading.value ? '正在读取…' : '此文件夹是空的'))
const uploadPercent = computed(() => {
  if (upload.value.totalBytes) return Math.min(100, Math.round((upload.value.sent / upload.value.totalBytes) * 100)) + '%'
  if (!upload.value.total) return '0%'
  return Math.min(100, Math.round((upload.value.done / upload.value.total) * 100)) + '%'
})
const remainText = computed(() => formatRemain(upload.value.eta))
const elapsedText = computed(() => formatElapsed(upload.value.elapsed))
const dropLabel = computed(() => {
  const hit = items.value.find((item) => item.path === dropPath.value)
  return hit ? hit.name : (crumbs.value.at(-1)?.name || '当前文件夹')
})
const activeSheet = computed(() => (preview.value.kind === 'sheet' ? preview.value.sheets?.[sheetAt.value] : null))
const tableRows = computed(() => activeSheet.value?.rows || preview.value.rows || [])
const paragraphs = computed(() => String(preview.value.text || '').split(/\n+/).map((item) => item.trim()).filter(Boolean))

const demoNow = new Date().toISOString()
const demoTree = {
  '': [{ name: '根目录', path: '/', dir: true, kind: 'drive', size: 0, modTime: demoNow, ext: '' }],
  '/': [
    { name: 'home', path: '/home', dir: true, kind: 'folder', size: 0, modTime: demoNow, ext: '' },
    { name: '说明.txt', path: '/说明.txt', dir: false, kind: 'file', size: 128, modTime: demoNow, ext: '.txt' },
    { name: '示意图.png', path: '/示意图.png', dir: false, kind: 'file', size: 24032, modTime: demoNow, ext: '.png' },
  ],
  '/home': [{ name: '文档', path: '/home/文档', dir: true, kind: 'folder', size: 0, modTime: demoNow, ext: '' }],
  '/home/文档': [{ name: '周报.docx', path: '/home/文档/周报.docx', dir: false, kind: 'file', size: 18432, modTime: demoNow, ext: '.docx' }],
}

watch(() => props.initialPath, (value) => {
  if (!value || value === path.value) return
  navigate(value)
})

watch(dialog, async (value) => {
  if (!value) return
  await nextTick()
  nameInput.value?.focus()
  if (value.mode === 'rename') nameInput.value?.setSelectionRange(0, value.select ?? value.value.length)
  else nameInput.value?.select()
})

onMounted(() => {
  document.addEventListener('click', closeMenu)
  window.addEventListener('keydown', onWindowKey)
  window.addEventListener('paste', onPaste)
  loadPlaces()
})
onBeforeUnmount(() => {
  document.removeEventListener('click', closeMenu)
  window.removeEventListener('keydown', onWindowKey)
  window.removeEventListener('paste', onPaste)
  stopPace()
  if (noticeTimer) window.clearTimeout(noticeTimer)
  revoke()
})

let noticeTimer = 0
function showNotice(text) {
  notice.value = text || ''
  if (noticeTimer) {
    window.clearTimeout(noticeTimer)
    noticeTimer = 0
  }
  if (!notice.value) return
  noticeTimer = window.setTimeout(() => {
    notice.value = ''
    noticeTimer = 0
  }, 5000)
}

function closeMenu() { menu.value = null }
function revoke() {
  if (blobUrl) URL.revokeObjectURL(blobUrl)
  blobUrl = ''
}
function when(value) {
  if (!value || String(value).startsWith('0001')) return ''
  return clock(value)
}
function glyph(item) {
  if (item.kind === 'drive') return 'drive'
  if (item.dir) return 'folder'
  const ext = (item.ext || '').toLowerCase()
  if (['.png', '.jpg', '.jpeg', '.gif', '.webp', '.bmp', '.svg', '.ico', '.avif', '.tif', '.tiff'].includes(ext)) return 'image'
  if (ext === '.pdf') return 'pdf'
  if (ext === '.doc' || ext === '.docx') return 'doc'
  if (ext === '.xls' || ext === '.xlsx' || ext === '.csv' || ext === '.tsv') return 'sheet'
  if (ext === '.ppt' || ext === '.pptx') return 'slides'
  return 'file'
}
function typeLabel(item) {
  if (item.kind === 'drive') return '本地磁盘'
  if (item.dir) return '文件夹'
  const ext = (item.ext || '').toLowerCase()
  const known = {
    '.png': 'PNG 图片', '.jpg': 'JPEG 图片', '.jpeg': 'JPEG 图片', '.gif': 'GIF 图片', '.webp': 'WebP 图片',
    '.bmp': 'BMP 图片', '.svg': 'SVG 图片', '.pdf': 'PDF 文档', '.txt': '文本文档', '.md': 'Markdown 文档',
    '.log': '日志文件', '.json': 'JSON 文件', '.csv': 'CSV 文档', '.tsv': 'TSV 文档', '.xml': 'XML 文档',
    '.docx': 'Word 文档', '.doc': 'Word 文档', '.xlsx': 'Excel 工作簿', '.xls': 'Excel 工作簿',
    '.pptx': 'PowerPoint 演示文稿', '.ppt': 'PowerPoint 演示文稿',
  }
  if (known[ext]) return known[ext]
  if (!ext) return '文件'
  return ext.slice(1).toUpperCase() + ' 文件'
}
function mark(key) {
  if (sortKey.value !== key) return ''
  return sortAsc.value ? ' ↑' : ' ↓'
}
function sortBy(key) {
  if (sortKey.value === key) sortAsc.value = !sortAsc.value
  else {
    sortKey.value = key
    sortAsc.value = key === 'name' || key === 'type'
  }
}
function cacheDirs(folder, rows) {
  treeKids.value = { ...treeKids.value, [folder]: (rows || []).filter((item) => item.dir) }
}
function hiddenQuery() {
  return showHidden.value ? '&hidden=1' : ''
}

async function loadPlaces() {
  if (isDemo()) {
    places.value = [
      { id: 'computer', name: '此电脑', path: '', kind: 'computer' },
      { id: 'home', name: '主目录', path: '/home', kind: 'home' },
      { id: 'documents', name: '文档', path: '/home/文档', kind: 'documents' },
    ]
    drives.value = [{ name: '根目录', path: '/', kind: 'drive' }]
    enabled.value = true
    await navigate(props.initialPath || '', false)
    return
  }
  try {
    const data = await api(filesAPI('/places'))
    enabled.value = !!data.enabled
    reason.value = data.reason || ''
    places.value = data.places || []
    drives.value = data.drives || []
    maxUpload.value = data.maxUpload || maxUpload.value
    if (enabled.value) await navigate(props.initialPath || '', false)
  } catch (err) {
    error.value = err.message
  }
}

async function loadList() {
  error.value = ''
  loading.value = true
  try {
    if (isDemo()) {
      const rows = demoTree[path.value] || []
      items.value = rows
      computer.value = path.value === ''
      parent.value = path.value === '/' || path.value === '' ? '' : path.value.split('/').slice(0, -1).join('/') || '/'
      crumbs.value = demoCrumbs(path.value)
      truncated.value = false
      cacheDirs(path.value, rows)
      return
    }
    const data = await api(filesAPI('?path=' + encodeURIComponent(path.value) + hiddenQuery()))
    items.value = data.items || []
    computer.value = !!data.computer
    parent.value = data.parent || ''
    path.value = data.path || ''
    crumbs.value = data.crumbs?.length ? data.crumbs : [{ name: '此电脑', path: '' }]
    truncated.value = !!data.truncated
    cacheDirs(data.path || '', items.value)
    try {
      await reveal(crumbs.value)
    } catch { /* 父目录不可读时，当前目录仍然显示 */ }
  } catch (err) {
    error.value = err.message
    items.value = []
  } finally {
    loading.value = false
  }
}

function demoCrumbs(value) {
  if (!value) return [{ name: '此电脑', path: '' }]
  const out = [{ name: '此电脑', path: '' }, { name: '根目录', path: '/' }]
  if (value === '/') return out
  let cur = ''
  for (const part of value.split('/').filter(Boolean)) {
    cur += '/' + part
    out.push({ name: part, path: cur })
  }
  return out
}

async function reveal(list) {
  const next = { ...expanded.value }
  for (const crumb of list) {
    if (crumb.path) next[crumb.path] = true
  }
  expanded.value = next
  for (const crumb of list) {
    if (!crumb.path || treeKids.value[crumb.path]) continue
    await loadTree(crumb.path)
  }
}

async function loadTree(folder) {
  if (isDemo()) {
    cacheDirs(folder, demoTree[folder] || [])
    return
  }
  const data = await api(filesAPI('?path=' + encodeURIComponent(folder) + hiddenQuery()))
  cacheDirs(folder, data.items || [])
}

async function toggleTree(item) {
  if (expanded.value[item.path]) {
    const next = { ...expanded.value }
    delete next[item.path]
    expanded.value = next
    return
  }
  expanded.value = { ...expanded.value, [item.path]: true }
  if (!treeKids.value[item.path]) {
    try { await loadTree(item.path) } catch (err) { error.value = err.message }
  }
}

async function navigate(next, record = true) {
  menu.value = null
  editing.value = false
  keyword.value = ''
  selected.value = []
  if (record) {
    const base = history.value.slice(0, historyAt.value + 1)
    if (base[base.length - 1] !== next) base.push(next)
    history.value = base
    historyAt.value = base.length - 1
  }
  path.value = next
  await loadList()
}
function back() {
  if (historyAt.value <= 0) return
  historyAt.value -= 1
  path.value = history.value[historyAt.value]
  keyword.value = ''
  selected.value = []
  loadList()
}
function forward() {
  if (historyAt.value >= history.value.length - 1) return
  historyAt.value += 1
  path.value = history.value[historyAt.value]
  keyword.value = ''
  selected.value = []
  loadList()
}
function up() { if (!computer.value) navigate(parent.value) }
function reload() {
  treeKids.value = {}
  loadList()
}
function onHidden() {
  localStorage.setItem('nwatch_files_hidden', showHidden.value ? '1' : '0')
  treeKids.value = {}
  loadList()
}
function startEdit() {
  pathDraft.value = path.value
  editing.value = true
  nextTick(() => pathInput.value?.focus())
}
function commitPath() {
  if (!editing.value) return
  editing.value = false
  const next = pathDraft.value.trim()
  if (next !== path.value) navigate(next)
}
function selectRow(item, event) {
  const ids = visibleItems.value.map((row) => row.path)
  if (event.shiftKey && anchor.value) {
    const a = ids.indexOf(anchor.value)
    const b = ids.indexOf(item.path)
    if (a >= 0 && b >= 0) {
      const [lo, hi] = a < b ? [a, b] : [b, a]
      selected.value = ids.slice(lo, hi + 1)
      return
    }
  }
  if (event.ctrlKey || event.metaKey) {
    const set = new Set(selected.value)
    if (set.has(item.path)) set.delete(item.path)
    else set.add(item.path)
    selected.value = [...set]
  } else {
    selected.value = [item.path]
  }
  anchor.value = item.path
}
function openItem(item) {
  if (item.dir) navigate(item.path)
  else openPreview(item)
}
function openSelected() {
  menu.value = null
  const row = selectedRows.value[0]
  if (row) openItem(row)
}
function onItemMenu(item, event) {
  if (!selected.value.includes(item.path)) {
    selected.value = [item.path]
    anchor.value = item.path
  }
  openMenu(event, false)
}
function onBlankMenu(event) {
  if (event.target.closest('tbody tr')) return
  openMenu(event, true)
}
function openMenu(event, blank) {
  menu.value = {
    x: Math.max(8, Math.min(event.clientX, window.innerWidth - 188)),
    y: Math.max(8, Math.min(event.clientY, window.innerHeight - 220)),
    blank,
  }
}
function startMkdir() {
  menu.value = null
  if (!inFolder.value) return
  dialog.value = { mode: 'mkdir', title: '新建文件夹', value: '新建文件夹', path: path.value }
}
function startRename() {
  menu.value = null
  const row = selectedRows.value[0]
  if (!row || row.kind === 'drive') return
  const dot = row.name.lastIndexOf('.')
  dialog.value = { mode: 'rename', title: '重命名', value: row.name, path: row.path, select: dot > 0 ? dot : row.name.length }
}
async function saveDialog() {
  const current = dialog.value
  if (!current) return
  const name = current.value.trim()
  if (!name || name === '.' || name === '..' || /[\\/]/.test(name)) {
    error.value = '名称不能包含斜线'
    return
  }
  error.value = ''
  showNotice('')
  if (isDemo()) {
    dialog.value = null
    showNotice('演示模式不会改动本机文件')
    return
  }
  try {
    if (current.mode === 'mkdir') await api(filesAPI('/mkdir'), { method: 'POST', body: { path: current.path, name } })
    else await api(filesAPI('/rename'), { method: 'POST', body: { path: current.path, name } })
    dialog.value = null
    treeKids.value = {}
    await loadList()
  } catch (err) {
    error.value = err.message
  }
}
async function removeSelected() {
  menu.value = null
  const rows = selectedRows.value.filter((item) => item.kind !== 'drive')
  if (!rows.length) return
  const folder = rows.some((item) => item.dir)
  const text = rows.length === 1 ? `删除「${rows[0].name}」？` : `删除选中的 ${rows.length} 项？`
  if (!window.confirm(text + (folder ? '文件夹会连同里面的内容一起删除。' : '删除后不能从这里恢复。'))) return
  if (isDemo()) {
    showNotice('演示模式不会改动本机文件')
    return
  }
  error.value = ''
  try {
    const data = await api(filesAPI('/delete'), { method: 'POST', body: { paths: rows.map((item) => item.path) } })
    showNotice(data.deleted ? `已删除 ${data.deleted} 项` : '')
    if (data.failed?.length) error.value = data.failed.map((item) => item.error).join('；')
    selected.value = []
    treeKids.value = {}
    await loadList()
  } catch (err) {
    error.value = err.message
  }
}
async function downloadSelected() {
  menu.value = null
  const rows = selectedRows.value
  if (!rows.length) return
  if (rows.length === 1) {
    const name = rows[0].dir ? rows[0].name + '.zip' : rows[0].name
    await downloadPath(rows[0].path, name)
    return
  }
  try {
    await download(filesAPI('/download'), '文件.zip', { method: 'POST', body: { paths: rows.map((item) => item.path) } })
  } catch (err) {
    error.value = err.message
  }
}
async function downloadPath(filePath, filename) {
  if (!filePath || isDemo()) {
    if (isDemo()) showNotice('演示模式不能下载本机文件')
    return
  }
  try {
    await download(filesAPI('/download?path=' + encodeURIComponent(filePath)), filename || 'download')
  } catch (err) {
    error.value = err.message
  }
}
async function openPreview(item) {
  revoke()
  sheetAt.value = 0
  if (isDemo()) {
    preview.value = item.ext === '.txt'
      ? { open: true, loading: false, kind: 'text', name: item.name, path: item.path, text: '这是演示模式下的文本预览。\n登录后可以预览本机上的图片、PDF、文本、Word、Excel 和 PowerPoint。' }
      : { open: true, loading: false, kind: 'unsupported', name: item.name, path: item.path, message: '演示模式只展示示例文本。登录后可以预览本机文件。' }
    return
  }
  preview.value = { open: true, loading: true, name: item.name, path: item.path }
  try {
    const data = await api(filesAPI('/preview?path=' + encodeURIComponent(item.path)))
    let url = ''
    if ((data.kind === 'image' || data.kind === 'pdf') && !data.message) {
      const blob = await fetchBlob(filesAPI('/raw?path=' + encodeURIComponent(item.path)))
      url = URL.createObjectURL(blob)
      blobUrl = url
    }
    preview.value = { open: true, loading: false, url, ...data }
  } catch (err) {
    preview.value = { open: true, loading: false, name: item.name, path: item.path, error: err.message }
  }
}
function closePreview() {
  preview.value = { open: false }
  revoke()
}
function pickFiles() { fileInput.value?.click() }
function pickFolder() { dirInput.value?.click() }
async function onPick(folder, event) {
  const files = [...event.target.files]
  event.target.value = ''
  const list = files.map((file) => ({ file, rel: folder ? (file.webkitRelativePath || file.name) : file.name }))
  await uploadEntries(list, path.value)
}
async function uploadEntries(list, dest) {
  menu.value = null
  if (!dest) {
    error.value = '请先进入一个文件夹再上传'
    return
  }
  if (!list.length) {
    error.value = '没有读到文件。空文件夹不会上传。'
    return
  }
  const limit = maxUpload.value || 2 * 1024 * 1024 * 1024
  const tooBig = list.find((item) => item.file.size > limit)
  if (tooBig) {
    error.value = `${tooBig.rel} 超过上传大小限制`
    return
  }
  if (isDemo()) {
    showNotice(`演示模式不会上传这 ${list.length} 个文件`)
    return
  }
  error.value = ''
  showNotice('')
  const totalBytes = list.reduce((sum, item) => sum + item.file.size, 0)
  const progress = new Map(list.map((item) => [item.rel, 0]))
  uploadSamples = []
  uploadStarted = performance.now()
  upload.value = { active: true, done: 0, total: list.length, sent: 0, totalBytes, label: list[0].rel, speed: 0, eta: null, elapsed: 0 }
  startPace()
  const queue = list.slice()
  let failed = null
  let done = 0
  let resumed = false
  const publish = (label) => {
    let sent = 0
    for (const value of progress.values()) sent += value
    const pace = applyPace(sent, totalBytes)
    upload.value = { ...upload.value, sent, label: label || upload.value.label, done, speed: pace.speed, eta: pace.eta, elapsed: pace.elapsed }
  }
  async function worker() {
    while (!failed) {
      const item = queue.shift()
      if (!item) return
      publish(item.rel)
      try {
        const continued = await uploadOne(item, dest, (sent) => {
          progress.set(item.rel, sent)
          publish(item.rel)
        })
        if (continued) resumed = true
        done += 1
        publish(item.rel)
      } catch (err) {
        failed = err
      }
    }
  }
  try {
    await Promise.all([worker(), worker()])
    if (failed) throw failed
    showNotice(resumed ? `已上传 ${done} 个文件，中断过的文件从断点继续` : `已上传 ${done} 个文件`)
    treeKids.value = {}
    await loadList()
  } catch (err) {
    error.value = err.message || '上传中断，再次上传同一文件会从断点继续'
    treeKids.value = {}
    await loadList()
  } finally {
    stopPace()
    uploadSamples = []
    upload.value = { active: false, done: 0, total: 0, sent: 0, totalBytes: 0, label: '', speed: 0, eta: null, elapsed: 0 }
  }
}
function applyPace(sent, totalBytes) {
  const pace = nextUploadPace(uploadSamples, sent, totalBytes, performance.now(), uploadStarted)
  uploadSamples = pace.samples
  return pace
}
function startPace() {
  stopPace()
  paceTimer = window.setInterval(() => {
    if (!upload.value.active) return
    const pace = applyPace(upload.value.sent, upload.value.totalBytes)
    upload.value = { ...upload.value, speed: pace.speed, eta: pace.eta, elapsed: pace.elapsed }
  }, 500)
}
function stopPace() {
  if (!paceTimer) return
  window.clearInterval(paceTimer)
  paceTimer = 0
}
async function uploadOne(item, dest, onSent) {
  const file = item.file
  let state = await api(filesAPI('/upload/resume'), { method: 'POST', body: { path: dest, name: item.rel, size: file.size } })
  let offset = Number(state.offset) || 0
  const chunk = Number(state.chunk) || 8 * 1024 * 1024
  const continued = offset > 0
  onSent(offset)
  let retries = 0
  while (!state.done && offset < file.size) {
    const end = Math.min(file.size, offset + chunk)
    const query = new URLSearchParams({ path: dest, name: item.rel, offset: String(offset) })
    try {
      state = await api(filesAPI('/upload/resume?' + query), {
        method: 'PUT',
        body: file.slice(offset, end),
        headers: { 'Content-Type': 'application/octet-stream' },
      })
      retries = 0
    } catch (err) {
      if (err.status !== 409 || retries >= 2) throw err
      retries += 1
      state = await api(filesAPI('/upload/resume'), { method: 'POST', body: { path: dest, name: item.rel, size: file.size } })
    }
    offset = Number(state.offset) || offset
    onSent(Math.min(file.size, offset))
  }
  return continued
}
function hasFiles(event) {
  return [...(event.dataTransfer?.types || [])].includes('Files')
}
function onDragEnter(event) {
  if (!hasFiles(event)) return
  dragDepth += 1
  dragging.value = true
  dropPath.value = path.value
}
function onDragOver(event, item) {
  if (!hasFiles(event)) return
  event.preventDefault()
  dragging.value = true
  dropPath.value = item?.dir ? item.path : path.value
}
function onDragLeave() {
  dragDepth = Math.max(0, dragDepth - 1)
  if (dragDepth === 0) dragging.value = false
}
async function onDrop(event) {
  event.preventDefault()
  dragging.value = false
  dragDepth = 0
  const dest = dropPath.value || path.value
  const out = []
  const entries = [...event.dataTransfer.items].map((item) => item.webkitGetAsEntry?.()).filter(Boolean)
  if (entries.length) {
    for (const entry of entries) await filesFromEntry(entry, '', out)
  } else {
    for (const file of event.dataTransfer.files) out.push({ file, rel: file.name })
  }
  await uploadEntries(out, dest)
}
function readEntries(reader) {
  return new Promise((resolve, reject) => {
    const all = []
    const next = () => reader.readEntries((batch) => {
      if (!batch.length) resolve(all)
      else {
        all.push(...batch)
        next()
      }
    }, reject)
    next()
  })
}
async function filesFromEntry(entry, prefix, out) {
  if (entry.isFile) {
    const file = await new Promise((resolve, reject) => entry.file(resolve, reject))
    out.push({ file, rel: prefix ? `${prefix}/${file.name}` : file.name })
    return
  }
  if (!entry.isDirectory) return
  const children = await readEntries(entry.createReader())
  const next = prefix ? `${prefix}/${entry.name}` : entry.name
  for (const child of children) await filesFromEntry(child, next, out)
}
function onPaste(event) {
  const tag = event.target?.tagName
  if (tag === 'INPUT' || tag === 'TEXTAREA') return
  const files = [...(event.clipboardData?.files || [])]
  if (!files.length || !canWrite.value) return
  event.preventDefault()
  uploadEntries(files.map((file) => ({ file, rel: file.name })), path.value)
}
function onWindowKey(event) {
  if (preview.value.open && event.key === 'Escape') {
    closePreview()
    return
  }
  const tag = event.target?.tagName
  if (tag === 'INPUT' || tag === 'TEXTAREA' || event.target?.isContentEditable) return
  if (event.key === 'Backspace') { event.preventDefault(); up() }
  else if (event.key === 'Delete') removeSelected()
  else if (event.key === 'F2') startRename()
  else if (event.key === 'Enter' && selectedRows.value.length === 1) openItem(selectedRows.value[0])
  else if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'a') {
    event.preventDefault()
    selected.value = visibleItems.value.map((item) => item.path)
  }
}
</script>
