<template>
  <div>
    <div class="page-head">
      <div>
        <h1>离线下载</h1>
        <p>把 HTTP、HTTPS、FTP 和种子下载到本机。关掉页面后任务会继续，文件保存在 {{ dir || '下载目录' }}。</p>
      </div>
      <div class="head-actions">
        <button class="btn ghost" :disabled="loading" @click="load">刷新</button>
        <button v-if="can('download.write')" class="btn primary" @click="openDialog">新增下载</button>
      </div>
    </div>
    <div v-if="error" class="alert-strip"><Icon name="alert" /> {{ error }}</div>
    <div v-if="notice" class="card card-pad" style="margin-bottom:14px">{{ notice }}</div>
    <div class="toolbar">
      <input v-model="keyword" class="search" placeholder="搜索名称、链接或状态" />
      <span class="demo-note" style="margin:0">{{ visibleItems.length }} / {{ items.length }} 个任务</span>
    </div>
    <div class="card table-wrap dl-table">
      <table>
        <thead>
          <tr><th>任务</th><th style="width:220px">进度</th><th style="width:120px">速度</th><th style="width:90px">状态</th><th style="width:220px">操作</th></tr>
        </thead>
        <tbody>
          <tr v-for="row in visibleItems" :key="row.id">
            <td>
              <b>{{ row.name }}</b>
              <small>{{ schemeLabel(row.scheme) }} · {{ row.source }}</small>
              <small v-if="row.error" class="dl-error">{{ row.error }}</small>
              <small v-if="row.savePath">{{ row.savePath }}</small>
            </td>
            <td>
              <div class="dl-bar"><i :style="{ width: bar(row) }"></i></div>
              <small>{{ bytes(row.done) }} / {{ row.size > 0 ? bytes(row.size) : '未知' }}</small>
            </td>
            <td>{{ row.status === 'downloading' ? bytes(row.speed) + '/s' : '' }}</td>
            <td><span class="status" :class="statusClass(row.status)">{{ statusLabel(row.status) }}</span></td>
            <td>
              <div class="actions-inline">
                <button v-if="can('download.write') && (row.status === 'downloading' || row.status === 'queued')" @click="act(row, 'pause')">暂停</button>
                <button v-if="can('download.write') && (row.status === 'paused' || row.status === 'failed')" @click="act(row, 'resume')">继续</button>
                <button v-if="can('download.write')" class="danger" @click="remove(row)">删除</button>
              </div>
            </td>
          </tr>
          <tr v-if="!visibleItems.length"><td colspan="5" class="empty">{{ items.length ? '没有匹配的任务' : '还没有下载任务' }}</td></tr>
        </tbody>
      </table>
    </div>
    <p class="demo-note">HTTP 和 FTP 支持断点续传。种子下载完成后即停止，不再继续做种。单个任务默认不超过 {{ maxHint }}。关闭本功能可设置 download.enabled 为 false。</p>
    <div v-if="dialog" class="modal-mask" @click.self="closeDialog" @keydown.esc="closeDialog">
      <form class="modal wide stack" role="dialog" aria-modal="true" aria-label="新增下载" @submit.prevent="create">
        <h3>新增下载</h3>
        <p class="demo-note" style="margin:0">支持 HTTP、HTTPS、FTP、FTPS 和磁力链接，每行一个地址。多条链接各自使用文件名。也可以在下面选择种子。文件保存在 {{ dir || '下载目录' }}，单个任务不超过 {{ maxHint }}。</p>
        <label class="field">
          <span>下载链接</span>
          <textarea ref="linksInput" v-model="urls" class="text dl-links" rows="6" placeholder="https://example.com/file.zip&#10;ftp://user:pass@host/path/file.bin&#10;magnet:?xt=urn:btih:"></textarea>
        </label>
        <label class="field">
          <span>名称</span>
          <input v-model="name" class="text" :disabled="linkCount !== 1" placeholder="只在添加一条链接或一个种子时使用，留空则用文件名" />
        </label>
        <div class="field">
          <span>种子文件</span>
          <div class="dl-file">
            <button type="button" class="btn ghost" :disabled="!torrent || busy" @click="pickTorrent">选择 .torrent</button>
            <b v-if="torrentFile">{{ torrentFile.name }}</b>
            <button v-if="torrentFile" type="button" class="link" @click="torrentFile = null">移除</button>
            <small v-else-if="!torrent">种子下载已关闭</small>
          </div>
        </div>
        <p v-if="dialogError" class="error dl-dialog-error">{{ dialogError }}</p>
        <div class="head-actions">
          <button class="btn ghost" type="button" @click="closeDialog">取消</button>
          <button class="btn primary" :disabled="busy">{{ busy ? '提交中' : '开始下载' }}</button>
        </div>
      </form>
    </div>
    <input ref="torrentInput" type="file" accept=".torrent,application/x-bittorrent" hidden @change="chooseTorrent" />
  </div>
</template>

<script setup>
import { computed, nextTick, onMounted, onUnmounted, ref } from 'vue'
import Icon from '../components/Icon.vue'
import { api } from '../api'
import { bytes, isDemo } from '../format'
import { can } from '../session'

const items = ref([])
const dir = ref('')
const torrent = ref(true)
const error = ref('')
const notice = ref('')
const loading = ref(false)
const busy = ref(false)
const dialog = ref(false)
const dialogError = ref('')
const urls = ref('')
const name = ref('')
const keyword = ref('')
const torrentFile = ref(null)
const torrentInput = ref(null)
const linksInput = ref(null)
const maxHint = '20GB'
let timer = 0

const demoItems = [
  { id: 1, name: '安装包.zip', scheme: 'https', source: 'https://example.com/app.zip', status: 'downloading', size: 104857600, done: 44040192, speed: 2400000, savePath: '', error: '' },
  { id: 2, name: '说明.pdf', scheme: 'http', source: 'http://example.com/readme.pdf', status: 'completed', size: 820000, done: 820000, speed: 0, savePath: '/var/lib/nwatch/downloads/说明.pdf', error: '' },
  { id: 3, name: '镜像', scheme: 'magnet', source: 'magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567', status: 'queued', size: 0, done: 0, speed: 0, savePath: '', error: '' },
]

const linkLines = computed(() => urls.value.split(/\r?\n/).map((line) => line.trim()).filter(Boolean))
const linkCount = computed(() => linkLines.value.length + (torrentFile.value ? 1 : 0))
const visibleItems = computed(() => {
  const q = keyword.value.trim().toLowerCase()
  if (!q) return items.value
  return items.value.filter((row) => [row.name, row.source, row.savePath, row.error, schemeLabel(row.scheme), statusLabel(row.status)].join(' ').toLowerCase().includes(q))
})

onMounted(() => {
  load()
  timer = window.setInterval(load, 2000)
  window.addEventListener('keydown', onKey)
})
onUnmounted(() => {
  window.clearInterval(timer)
  window.removeEventListener('keydown', onKey)
})

function onKey(event) {
  if (event.key === 'Escape' && dialog.value) closeDialog()
}
function schemeLabel(scheme) {
  return { http: 'HTTP', https: 'HTTPS', ftp: 'FTP', ftps: 'FTPS', magnet: '磁力链接', torrent: '种子' }[scheme] || scheme
}
function statusLabel(status) {
  return { queued: '排队中', downloading: '下载中', paused: '已暂停', completed: '已完成', failed: '失败' }[status] || status
}
function statusClass(status) {
  if (status === 'completed') return 'UP'
  if (status === 'failed') return 'DOWN'
  if (status === 'paused') return 'PAUSED'
  return ''
}
function bar(row) {
  if (!row.size) return row.status === 'completed' ? '100%' : '0%'
  return Math.min(100, Math.round((row.done / row.size) * 100)) + '%'
}

async function load() {
  if (isDemo()) {
    items.value = demoItems
    dir.value = '/var/lib/nwatch/downloads'
    return
  }
  loading.value = true
  try {
    const data = await api('/api/downloads')
    items.value = data.items || []
    dir.value = data.dir || ''
    torrent.value = data.torrent !== false
    if (data.enabled === false) notice.value = '离线下载已关闭'
  } catch (err) {
    error.value = err.message
  } finally {
    loading.value = false
  }
}

function openDialog() {
  urls.value = ''
  name.value = ''
  torrentFile.value = null
  dialogError.value = ''
  dialog.value = true
  nextTick(() => linksInput.value?.focus())
}
function closeDialog(force = false) {
  if (busy.value && force !== true) return
  dialog.value = false
}
function pickTorrent() { torrentInput.value?.click() }
function chooseTorrent(event) {
  torrentFile.value = event.target.files?.[0] || null
  event.target.value = ''
}

async function create() {
  dialogError.value = ''
  notice.value = ''
  const lines = linkLines.value
  if (!lines.length && !torrentFile.value) {
    dialogError.value = '请填写链接，或选择一个种子文件'
    return
  }
  if (isDemo()) {
    notice.value = '演示模式不会开始下载'
    closeDialog()
    return
  }
  busy.value = true
  const failures = []
  const failedLinks = []
  let added = 0
  const singleName = linkCount.value === 1 ? name.value.trim() : ''
  try {
    for (const link of lines) {
      try {
        await api('/api/downloads', { method: 'POST', body: { url: link, name: lines.length === 1 && !torrentFile.value ? singleName : '' } })
        added++
      } catch (err) {
        failedLinks.push(link)
        failures.push(`${link}：${err.message}`)
      }
    }
    if (torrentFile.value) {
      try {
        const form = new FormData()
        form.append('file', torrentFile.value, torrentFile.value.name)
        if (!lines.length && singleName) form.append('name', singleName)
        await api('/api/downloads/torrent', { method: 'POST', body: form })
        added++
        torrentFile.value = null
      } catch (err) {
        failures.push(`${torrentFile.value.name}：${err.message}`)
      }
    }
    urls.value = failedLinks.join('\n')
    if (failures.length) dialogError.value = failures.join('\n')
    if (added) {
      notice.value = added > 1 ? `已加入 ${added} 个任务` : '已加入下载队列'
      await load()
    }
    if (!failures.length) closeDialog(true)
  } finally {
    busy.value = false
  }
}

async function act(row, action) {
  error.value = ''
  if (isDemo()) {
    row.status = action === 'pause' ? 'paused' : 'downloading'
    return
  }
  try {
    await api(`/api/downloads/${row.id}/${action}`, { method: 'POST' })
    await load()
  } catch (err) {
    error.value = err.message
  }
}

async function remove(row) {
  if (!window.confirm(`删除「${row.name}」？已下载的文件也会删除。`)) return
  if (isDemo()) {
    items.value = items.value.filter((item) => item.id !== row.id)
    return
  }
  try {
    await api(`/api/downloads/${row.id}`, { method: 'DELETE' })
    await load()
  } catch (err) {
    error.value = err.message
  }
}
</script>
