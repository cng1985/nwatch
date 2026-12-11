<template>
  <div>
    <div class="page-head">
      <div>
        <h1>离线下载</h1>
        <p>把 HTTP、HTTPS、FTP 和种子下载到本机。关掉页面后任务会继续，文件保存在 {{ dir || '下载目录' }}。</p>
      </div>
      <button class="btn ghost" :disabled="loading" @click="load">刷新</button>
    </div>
    <div v-if="error" class="alert-strip"><Icon name="alert" /> {{ error }}</div>
    <div v-if="notice" class="card card-pad" style="margin-bottom:14px">{{ notice }}</div>
    <form v-if="can('download.write')" class="card card-pad dl-form" @submit.prevent="create">
      <label class="field"><span>链接</span><input v-model="url" class="text" placeholder="https://、ftp:// 或 magnet:?xt=urn:btih:" /></label>
      <label class="field"><span>名称（可选）</span><input v-model="name" class="text" placeholder="留空则使用文件名" /></label>
      <div class="head-actions">
        <button class="btn primary" :disabled="busy">开始下载</button>
        <button class="btn ghost" type="button" :disabled="busy || !torrent" @click="pickTorrent">上传种子</button>
      </div>
    </form>
    <div class="card table-wrap dl-table" style="margin-top:14px">
      <table>
        <thead>
          <tr><th>任务</th><th style="width:220px">进度</th><th style="width:120px">速度</th><th style="width:90px">状态</th><th style="width:220px">操作</th></tr>
        </thead>
        <tbody>
          <tr v-for="row in items" :key="row.id">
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
          <tr v-if="!items.length"><td colspan="5" class="empty">还没有下载任务</td></tr>
        </tbody>
      </table>
    </div>
    <p class="demo-note">HTTP 和 FTP 支持断点续传。种子下载完成后即停止，不再继续做种。单个任务默认不超过 {{ maxHint }}。关闭本功能可设置 download.enabled 为 false。</p>
    <input ref="torrentInput" type="file" accept=".torrent,application/x-bittorrent" hidden @change="uploadTorrent" />
  </div>
</template>

<script setup>
import { onMounted, onUnmounted, ref } from 'vue'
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
const url = ref('')
const name = ref('')
const torrentInput = ref(null)
const maxHint = '20GB'
let timer = 0

const demoItems = [
  { id: 1, name: '安装包.zip', scheme: 'https', source: 'https://example.com/app.zip', status: 'downloading', size: 104857600, done: 44040192, speed: 2400000, savePath: '', error: '' },
  { id: 2, name: '说明.pdf', scheme: 'http', source: 'http://example.com/readme.pdf', status: 'completed', size: 820000, done: 820000, speed: 0, savePath: '/var/lib/nwatch/downloads/说明.pdf', error: '' },
  { id: 3, name: '镜像', scheme: 'magnet', source: 'magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567', status: 'queued', size: 0, done: 0, speed: 0, savePath: '', error: '' },
]

onMounted(() => {
  load()
  timer = window.setInterval(load, 2000)
})
onUnmounted(() => window.clearInterval(timer))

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

async function create() {
  error.value = ''
  notice.value = ''
  const link = url.value.trim()
  if (!link) {
    error.value = '请填写链接'
    return
  }
  if (isDemo()) {
    notice.value = '演示模式不会开始下载'
    return
  }
  busy.value = true
  try {
    await api('/api/downloads', { method: 'POST', body: { url: link, name: name.value.trim() } })
    url.value = ''
    name.value = ''
    notice.value = '已加入下载队列'
    await load()
  } catch (err) {
    error.value = err.message
  } finally {
    busy.value = false
  }
}

function pickTorrent() { torrentInput.value?.click() }

async function uploadTorrent(event) {
  const file = event.target.files?.[0]
  event.target.value = ''
  if (!file) return
  if (isDemo()) {
    notice.value = '演示模式不会上传种子'
    return
  }
  error.value = ''
  busy.value = true
  try {
    const form = new FormData()
    form.append('file', file, file.name)
    if (name.value.trim()) form.append('name', name.value.trim())
    await api('/api/downloads/torrent', { method: 'POST', body: form })
    name.value = ''
    notice.value = '种子已加入队列'
    await load()
  } catch (err) {
    error.value = err.message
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
