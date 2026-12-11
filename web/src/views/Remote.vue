<template>
  <div class="remote-page" :class="{ full: fullscreen }">
    <div class="page-head">
      <div>
        <h1>远程终端</h1>
        <p>连接 SSH 主机后可以开终端、看文件夹，并采样这台机器的 CPU、内存和进程。</p>
      </div>
      <div class="head-actions">
        <button class="btn ghost" :disabled="loading" @click="load">刷新</button>
        <button v-if="canWrite" class="btn ghost" @click="keyOpen = true">证书管理</button>
        <button v-if="canWrite" class="btn primary" @click="openHost()">新建会话</button>
      </div>
    </div>
    <div v-if="error" class="alert-strip"><Icon name="alert" /> {{ error }}</div>
    <div v-if="notice" class="card card-pad" style="margin-bottom:10px">{{ notice }}</div>
    <div class="remote-body" :class="{ 'side-off': !sideOpen }">
      <aside class="card remote-side" :class="{ collapsed: !sideOpen }">
        <div class="remote-tools">
          <button type="button" class="btn ghost remote-fold" :aria-label="sideOpen ? '收起会话' : '展开会话'" @click="toggleSide">{{ sideOpen ? '收起' : '会话' }}</button>
          <input v-show="sideOpen" v-model="keyword" class="search" placeholder="搜索名称、主机或用户名" />
        </div>
        <div v-show="sideOpen" class="remote-list">
          <div v-for="item in filtered" :key="item.id" class="remote-item" :class="{ on: session && session.hostId === item.id }">
            <button type="button" class="remote-key" @click="connectHost(item)">
              <b>{{ item.name }}</b>
              <small>{{ item.username }}@{{ item.host }}:{{ item.port }}</small>
              <small>{{ item.authMode === 'key' ? '证书' : '密码' }}{{ item.keyName ? ' · ' + item.keyName : '' }}{{ item.hostKey ? ' · 已信任' : ' · 未信任' }}</small>
            </button>
            <div class="actions-inline">
              <button v-if="canUse" type="button" @click="connectHost(item)">连接</button>
              <button v-if="canWrite" type="button" @click="openHost(item)">编辑</button>
              <button v-if="canWrite" type="button" class="danger" @click="removeHost(item)">删除</button>
            </div>
          </div>
          <p v-if="!filtered.length" class="empty">{{ hosts.length ? '没有匹配的会话' : '还没有远程会话' }}</p>
        </div>
      </aside>
      <section class="remote-main">
        <div v-if="!session" class="card card-pad">从左侧选择一台主机。第一次连接时会显示主机密钥指纹，确认后才会登录。</div>
        <template v-else>
          <div class="remote-switch">
            <button type="button" class="btn ghost" :class="{ on: pane === 'term' }" @click="showTerm">终端</button>
            <button type="button" class="btn ghost" :class="{ on: pane === 'files' }" @click="pane = 'files'">文件夹</button>
            <button type="button" class="btn ghost" :class="{ on: pane === 'monitor' }" @click="pane = 'monitor'">监控</button>
            <span class="demo-note remote-who">{{ session.username }}@{{ session.host }}:{{ session.port }}</span>
            <span v-if="stats && !stats.message" class="remote-chip">CPU {{ Number(stats.cpuPercent || 0).toFixed(0) }}% · 内存 {{ Number(stats.memPercent || 0).toFixed(0) }}%</span>
            <button v-if="pane === 'term'" type="button" class="btn ghost" @click="openCurrentFolder">当前目录</button>
            <button type="button" class="btn ghost" @click="toggleFull">{{ fullscreen ? '退出全屏' : '全屏' }}</button>
            <button type="button" class="btn ghost" @click="reconnect">重新连接</button>
            <button type="button" class="btn ghost" @click="disconnect">断开</button>
          </div>
          <div class="remote-stage">
            <div v-show="pane === 'term'" id="remote-term" class="term-host remote-term"></div>
            <Files v-if="pane === 'files'" :key="session.sessionId + ':' + folderToken" embedded write-perm="remote.use" :api-base="filesBase" :initial-path="folderPath" />
            <div v-if="pane === 'monitor'" class="remote-monitor">
              <p v-if="statsError" class="error">{{ statsError }}</p>
              <p v-else-if="!stats" class="empty">正在读取这台主机的资源…</p>
              <template v-else>
                <p v-if="stats.message" class="demo-note">{{ stats.message }}</p>
                <div class="meters">
                  <div class="card meter">
                    <div class="label"><Icon name="cpu" /> CPU</div>
                    <div class="value">{{ Number(stats.cpuPercent || 0).toFixed(1) }}<small>%</small></div>
                    <div class="meta">{{ stats.cpuCount || 1 }} 核 · 负载 {{ Number(stats.load1 || 0).toFixed(2) }} / {{ Number(stats.load5 || 0).toFixed(2) }} / {{ Number(stats.load15 || 0).toFixed(2) }}</div>
                    <span class="bar" :class="tone(stats.cpuPercent)"><i :style="{ width: Math.min(stats.cpuPercent || 0, 100) + '%' }"></i></span>
                  </div>
                  <div class="card meter">
                    <div class="label"><Icon name="mem" /> 内存</div>
                    <div class="value">{{ Number(stats.memPercent || 0).toFixed(1) }}<small>%</small></div>
                    <div class="meta">{{ bytes(stats.memUsed) }} / {{ bytes(stats.memTotal) }}<template v-if="stats.swapTotal"> · 交换 {{ Number(stats.swapPercent || 0).toFixed(1) }}%</template></div>
                    <span class="bar" :class="tone(stats.memPercent)"><i :style="{ width: Math.min(stats.memPercent || 0, 100) + '%' }"></i></span>
                  </div>
                  <div class="card meter">
                    <div class="label"><Icon name="disk" /> 磁盘</div>
                    <div class="value">{{ rootDisk.percent.toFixed(1) }}<small>%</small></div>
                    <div class="meta">{{ bytes(rootDisk.used) }} / {{ bytes(rootDisk.total) }} · {{ rootDisk.path || '/' }}</div>
                    <span class="bar" :class="tone(rootDisk.percent)"><i :style="{ width: Math.min(rootDisk.percent || 0, 100) + '%' }"></i></span>
                  </div>
                </div>
                <div class="card table-wrap" style="margin-bottom:12px">
                  <h2 style="padding:14px 16px 0">磁盘分区</h2>
                  <table>
                    <thead><tr><th>挂载点</th><th>类型</th><th>已用</th><th>容量</th><th>使用率</th></tr></thead>
                    <tbody>
                      <tr v-for="disk in stats.disks || []" :key="disk.path">
                        <td>{{ disk.path }}</td>
                        <td>{{ disk.fsType || '-' }}</td>
                        <td>{{ bytes(disk.used) }}</td>
                        <td>{{ bytes(disk.total) }}</td>
                        <td><span class="bar" :class="tone(disk.percent)"><i :style="{ width: Math.min(disk.percent || 0, 100) + '%' }"></i></span><span class="pct">{{ Number(disk.percent || 0).toFixed(1) }}%</span></td>
                      </tr>
                      <tr v-if="!(stats.disks || []).length"><td colspan="5" class="empty">没有读到磁盘</td></tr>
                    </tbody>
                  </table>
                </div>
                <div class="card table-wrap">
                  <div class="card-title" style="padding:14px 16px 0">
                    <div>
                      <h2>进程</h2>
                      <p>{{ stats.hostname || session.host }} · 已运行 {{ uptimeText(stats.uptime) }} · 每 4 秒刷新</p>
                    </div>
                  </div>
                  <table>
                    <thead><tr><th>PID</th><th>用户</th><th>进程</th><th>CPU</th><th>内存</th></tr></thead>
                    <tbody>
                      <tr v-for="row in stats.processes || []" :key="row.pid">
                        <td class="pct">{{ row.pid }}</td>
                        <td>{{ row.user || '-' }}</td>
                        <td>{{ row.name || '-' }}</td>
                        <td class="pct">{{ Number(row.cpuPercent || 0).toFixed(1) }}%</td>
                        <td class="pct">{{ bytes(row.memBytes) }} · {{ Number(row.memPercent || 0).toFixed(1) }}%</td>
                      </tr>
                      <tr v-if="!(stats.processes || []).length"><td colspan="5" class="empty">没有读到进程</td></tr>
                    </tbody>
                  </table>
                </div>
              </template>
            </div>
          </div>
        </template>
      </section>
    </div>

    <div v-if="hostForm" class="modal-mask" @click.self="closeHostForm">
      <form class="modal wide stack" role="dialog" aria-modal="true" aria-label="远程会话" @submit.prevent="saveHost(false)">
        <h3>{{ hostForm.id ? '编辑会话' : '新建会话' }}</h3>
        <label class="field"><span>名称</span><input v-model="hostForm.name" class="text" required maxlength="80" /></label>
        <div class="form-grid">
          <label class="field"><span>主机</span><input v-model="hostForm.host" class="text" required placeholder="10.0.0.8 或主机名" /></label>
          <label class="field"><span>端口</span><input v-model.number="hostForm.port" class="text" type="number" min="1" max="65535" required /></label>
        </div>
        <label class="field"><span>用户名</span><input v-model="hostForm.username" class="text" required maxlength="64" /></label>
        <div class="field">
          <span>登录方式</span>
          <label><input v-model="hostForm.authMode" type="radio" value="password" /> 账号密码</label>
          <label><input v-model="hostForm.authMode" type="radio" value="key" /> 登录证书</label>
        </div>
        <label v-if="hostForm.authMode === 'password'" class="field">
          <span>密码</span>
          <input v-model="hostForm.password" class="text" type="password" autocomplete="new-password" :placeholder="hostForm.id ? '留空则保持已保存的密码' : ''" />
        </label>
        <label v-else class="field">
          <span>登录证书</span>
          <select v-model.number="hostForm.keyId" class="text">
            <option :value="0">请选择</option>
            <option v-for="item in keys" :key="item.id" :value="item.id">{{ item.name }} · {{ item.fingerprint }}</option>
          </select>
        </label>
        <p v-if="dialogError" class="error">{{ dialogError }}</p>
        <div class="head-actions">
          <button class="btn ghost" type="button" @click="closeHostForm">取消</button>
          <button class="btn ghost" type="button" :disabled="busy" @click="saveHost(true)">保存并连接</button>
          <button class="btn primary" :disabled="busy">保存</button>
        </div>
      </form>
    </div>

    <div v-if="ask && ask.mode === 'password'" class="modal-mask" @click.self="ask = null">
      <form class="modal stack" role="dialog" aria-modal="true" aria-label="输入密码" @submit.prevent="connectHost(ask.host, { password: ask.password })">
        <h3>输入密码</h3>
        <p class="demo-note" style="margin:0">{{ ask.host.username }}@{{ ask.host.host }} 没有保存密码。这次输入的密码不会写入会话。</p>
        <label class="field"><span>密码</span><input v-model="ask.password" class="text" type="password" autocomplete="current-password" /></label>
        <div class="head-actions">
          <button class="btn ghost" type="button" @click="ask = null">取消</button>
          <button class="btn primary">连接</button>
        </div>
      </form>
    </div>

    <div v-if="ask && ask.mode === 'hostkey'" class="modal-mask">
      <div class="modal stack" role="dialog" aria-modal="true" aria-label="确认主机密钥">
        <h3>{{ ask.changed ? '主机密钥已变化' : '确认主机密钥' }}</h3>
        <p>{{ ask.changed ? '这台主机的密钥与上次保存的不一致。只有确认服务器密钥是你更换的，才继续连接。' : '第一次连接这台主机。请核对指纹后再信任。' }}</p>
        <p><b>{{ ask.host.username }}@{{ ask.host.host }}:{{ ask.host.port }}</b></p>
        <p><code>{{ ask.keyType }}</code></p>
        <p><code>{{ ask.fingerprint }}</code></p>
        <div class="head-actions">
          <button class="btn ghost" type="button" @click="ask = null">取消</button>
          <button class="btn primary" type="button" @click="connectHost(ask.host, { password: ask.password, acceptHostKey: true })">信任并连接</button>
        </div>
      </div>
    </div>

    <div v-if="keyOpen" class="modal-mask" @click.self="closeKeys">
      <div class="modal wide stack" role="dialog" aria-modal="true" aria-label="登录证书">
        <h3>登录证书</h3>
        <p class="demo-note" style="margin:0">私钥加密后保存，列表只显示公钥和指纹。把公钥放到服务器的 authorized_keys 后，就可以用证书登录。</p>
        <div class="table-wrap remote-keys">
          <table>
            <thead><tr><th>名称</th><th>类型</th><th>指纹</th><th style="width:180px">操作</th></tr></thead>
            <tbody>
              <tr v-for="item in keys" :key="item.id" :class="{ 'remote-key on': selectedKey && selectedKey.id === item.id }">
                <td>{{ item.name }}</td>
                <td>{{ item.type }}</td>
                <td><code>{{ item.fingerprint }}</code></td>
                <td>
                  <div class="actions-inline">
                    <button type="button" @click="selectedKey = item; exported = ''">公钥</button>
                    <button v-if="canWrite" type="button" @click="exportKey(item)">导出</button>
                    <button v-if="canWrite" type="button" class="danger" @click="removeKey(item)">删除</button>
                  </div>
                </td>
              </tr>
              <tr v-if="!keys.length"><td colspan="4" class="empty">还没有登录证书</td></tr>
            </tbody>
          </table>
        </div>
        <label v-if="selectedKey" class="field">
          <span>{{ selectedKey.name }} 的公钥</span>
          <textarea class="text" rows="3" readonly :value="selectedKey.publicKey"></textarea>
        </label>
        <label v-if="exported" class="field">
          <span>私钥只在这里显示，请妥善保存</span>
          <textarea class="text" rows="6" readonly :value="exported"></textarea>
        </label>
        <form class="stack" @submit.prevent="addKey">
          <label class="field"><span>名称</span><input v-model="keyForm.name" class="text" maxlength="80" required /></label>
          <div class="field">
            <span>私钥</span>
            <div class="remote-upload">
              <button type="button" class="btn ghost" @click="keyFile.click()">上传私钥</button>
              <small v-if="keyFileName">已选择 {{ keyFileName }}</small>
              <small v-else>也可以把 OpenSSH 或 PEM 私钥贴在下面</small>
            </div>
            <textarea v-model="keyForm.privateKey" class="text" rows="5" placeholder="粘贴 OpenSSH 或 PEM 私钥"></textarea>
            <input ref="keyFile" type="file" hidden @change="onKeyFile" />
          </div>
          <label class="field"><span>私钥口令</span><input v-model="keyForm.passphrase" class="text" type="password" autocomplete="new-password" placeholder="私钥没有口令就留空" /></label>
          <p v-if="dialogError" class="error">{{ dialogError }}</p>
          <div class="head-actions">
            <button class="btn ghost" type="button" :disabled="busy" @click="generateKey('ed25519')">生成 Ed25519</button>
            <button class="btn ghost" type="button" :disabled="busy" @click="generateKey('rsa')">生成 RSA</button>
            <button class="btn primary" :disabled="busy">添加证书</button>
            <button class="btn ghost" type="button" @click="closeKeys">关闭</button>
          </div>
        </form>
      </div>
    </div>
  </div>
</template>

<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import '@xterm/xterm/css/xterm.css'
import Files from './Files.vue'
import Icon from '../components/Icon.vue'
import { api } from '../api'
import { bytes, isDemo } from '../format'
import { can } from '../session'

const hosts = ref([])
const keys = ref([])
const keyword = ref('')
const error = ref('')
const notice = ref('')
const loading = ref(false)
const busy = ref(false)
const dialogError = ref('')
const session = ref(null)
const pane = ref('term')
const hostForm = ref(null)
const keyOpen = ref(false)
const keyForm = ref({ name: '', privateKey: '', passphrase: '' })
const selectedKey = ref(null)
const exported = ref('')
const ask = ref(null)
const sideOpen = ref(localStorage.getItem('nwatch_remote_side') !== '0')
const fullscreen = ref(false)
const folderPath = ref('')
const folderToken = ref(0)
const stats = ref(null)
const statsError = ref('')
const keyFile = ref(null)
const keyFileName = ref('')
let statsTimer = 0
let statsBusy = false

const term = { term: null, fit: null, socket: null, observer: null }
let disposed = false

const canWrite = computed(() => isDemo() || can('remote.write'))
const canUse = computed(() => isDemo() || can('remote.use'))
const filtered = computed(() => {
  const q = keyword.value.trim().toLowerCase()
  return hosts.value.filter((item) => !q || [item.name, item.host, item.username, item.keyName].join(' ').toLowerCase().includes(q))
})
const filesBase = computed(() => (session.value ? `/api/remote/sessions/${session.value.sessionId}/files` : '/api/files'))
const rootDisk = computed(() => {
  const disks = stats.value?.disks || []
  return disks.find((item) => item.path === '/') || disks[0] || { path: '/', percent: 0, used: 0, total: 0 }
})

watch(pane, async (value) => {
  if (value === 'monitor' && isDemo()) showDemoStats()
  if (value !== 'term') return
  await nextTick()
  term.fit?.fit()
  term.term?.focus()
})

onMounted(() => {
  window.addEventListener('keydown', onKeydown)
  load()
})
onBeforeUnmount(() => {
  disposed = true
  window.removeEventListener('keydown', onKeydown)
  stopStats()
  destroyTerm()
})

async function load() {
  if (isDemo()) {
    hosts.value = [
      { id: 1, name: '生产跳板', host: '10.0.0.8', port: 22, username: 'ops', authMode: 'key', keyName: '运维证书', hostKey: 'SHA256:demo', hasPassword: false },
      { id: 2, name: '测试机', host: '192.168.1.20', port: 22, username: 'root', authMode: 'password', hasPassword: true, hostKey: '' },
    ]
    keys.value = [{ id: 1, name: '运维证书', type: 'ssh-ed25519', fingerprint: 'SHA256:demo', publicKey: 'ssh-ed25519 AAAA 运维证书' }]
    return
  }
  loading.value = true
  error.value = ''
  try {
    const [hostRows, keyRows] = await Promise.all([
      api('/api/remote/hosts'),
      api('/api/remote/keys'),
    ])
    hosts.value = hostRows || []
    keys.value = keyRows || []
  } catch (err) {
    error.value = err.message
  } finally {
    loading.value = false
  }
}

function openHost(row) {
  dialogError.value = ''
  hostForm.value = row
    ? { id: row.id, name: row.name, host: row.host, port: row.port, username: row.username, authMode: row.authMode, password: '', keyId: row.keyId || 0 }
    : { name: '', host: '', port: 22, username: '', authMode: 'password', password: '', keyId: 0 }
}

function closeHostForm() {
  if (busy.value) return
  hostForm.value = null
  dialogError.value = ''
}

function closeKeys() {
  if (busy.value) return
  keyOpen.value = false
  exported.value = ''
  keyFileName.value = ''
  dialogError.value = ''
}

async function saveHost(connectAfter) {
  const form = hostForm.value
  if (!form) return
  if (isDemo()) {
    notice.value = '演示模式不会保存会话'
    hostForm.value = null
    return
  }
  dialogError.value = ''
  busy.value = true
  try {
    const body = {
      name: form.name,
      host: form.host,
      port: Number(form.port) || 22,
      username: form.username,
      authMode: form.authMode,
      password: form.password,
      keyId: Number(form.keyId) || 0,
    }
    const saved = form.id
      ? await api('/api/remote/hosts/' + form.id, { method: 'PUT', body })
      : await api('/api/remote/hosts', { method: 'POST', body })
    hostForm.value = null
    await load()
    if (connectAfter) await connectHost(saved, { password: form.password })
  } catch (err) {
    dialogError.value = err.message
  } finally {
    busy.value = false
  }
}

async function removeHost(item) {
  if (!window.confirm(`删除会话「${item.name}」？已保存的密码会一起删除。`)) return
  if (isDemo()) {
    hosts.value = hosts.value.filter((row) => row.id !== item.id)
    return
  }
  try {
    await api('/api/remote/hosts/' + item.id, { method: 'DELETE' })
    if (session.value?.hostId === item.id) await disconnect()
    await load()
  } catch (err) {
    error.value = err.message
  }
}

async function connectHost(host, extra = {}) {
  if (!host || !canUse.value) return
  if (isDemo()) {
    ask.value = null
    await openSession({
      status: 'connected',
      sessionId: 'demo',
      hostId: host.id,
      name: host.name,
      host: host.host,
      port: host.port,
      username: host.username,
      ticket: '',
    })
    return
  }
  if (host.authMode === 'password' && !host.hasPassword && !extra.password) {
    ask.value = { mode: 'password', host, password: '' }
    return
  }
  error.value = ''
  try {
    const data = await api('/api/remote/sessions', {
      method: 'POST',
      body: { hostId: host.id, password: extra.password || '', acceptHostKey: !!extra.acceptHostKey },
    })
    if (data.status === 'confirm') {
      ask.value = {
        mode: 'hostkey',
        host,
        password: extra.password || '',
        fingerprint: data.fingerprint,
        keyType: data.keyType,
        changed: !!data.changed,
      }
      return
    }
    ask.value = null
    await openSession(data)
    await load()
  } catch (err) {
    error.value = err.message
  }
}

async function openSession(data) {
  await disconnect(false)
  session.value = data
  pane.value = 'term'
  await nextTick()
  if (disposed) return
  mountTerm()
  if (isDemo() || data.sessionId === 'demo') {
    term.term?.writeln('演示模式不会连接远程主机。')
    term.term?.writeln('登录后可以保存会话，用密码或证书连接，浏览远程文件夹，并查看资源监控。')
    showDemoStats()
    return
  }
  await openSocket(data.ticket)
  startStats()
}

function mountTerm() {
  const el = document.getElementById('remote-term')
  if (!el) return
  destroyTerm()
  const view = new Terminal({
    cursorBlink: true,
    fontSize: 14,
    lineHeight: 1.2,
    fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace',
    theme: {
      background: '#0c1e27',
      foreground: '#d7e4ec',
      cursor: '#2fde9a',
      cursorAccent: '#0c1e27',
      selectionBackground: 'rgba(47, 222, 154, 0.28)',
    },
    scrollback: 5000,
  })
  const fit = new FitAddon()
  view.loadAddon(fit)
  view.open(el)
  fit.fit()
  view.onData((chunk) => {
    if (term.socket && term.socket.readyState === WebSocket.OPEN) {
      term.socket.send(new TextEncoder().encode(chunk))
    }
  })
  const observer = new ResizeObserver(() => {
    fit.fit()
    sendResize()
  })
  observer.observe(el)
  term.term = view
  term.fit = fit
  term.observer = observer
  view.focus()
}

function sendResize() {
  if (!term.term || !term.socket || term.socket.readyState !== WebSocket.OPEN) return
  if (term.term.cols < 20 || term.term.rows < 5) return
  term.socket.send(JSON.stringify({ type: 'resize', cols: term.term.cols, rows: term.term.rows }))
}

function wsURL(ticket) {
  const proto = location.protocol === 'https:' ? 'wss:' : 'ws:'
  const query = new URLSearchParams({
    ticket,
    cols: String(term.term?.cols || 80),
    rows: String(term.term?.rows || 24),
  })
  return `${proto}//${location.host}/api/remote/ws?${query}`
}

async function openSocket(ticket) {
  if (!ticket || disposed) return
  closeSocket()
  const ws = new WebSocket(wsURL(ticket))
  term.socket = ws
  ws.binaryType = 'arraybuffer'
  ws.onopen = () => sendResize()
  ws.onmessage = (ev) => {
    if (term.socket !== ws || !term.term) return
    if (typeof ev.data === 'string') {
      let msg
      try { msg = JSON.parse(ev.data) } catch { return }
      if (msg.type === 'exit' || msg.type === 'error') {
        const text = msg.message || '会话已结束'
        term.term.write(`\r\n\x1b[90m${text}\x1b[0m\r\n`)
      }
      return
    }
    term.term.write(new Uint8Array(ev.data))
  }
  ws.onclose = () => {
    if (term.socket === ws) term.socket = null
  }
}

async function reconnect() {
  if (!session.value || isDemo() || session.value.sessionId === 'demo') return
  try {
    const data = await api('/api/remote/sessions/' + session.value.sessionId + '/ticket', { method: 'POST', body: {} })
    closeSocket()
    await openSocket(data.ticket)
  } catch (err) {
    error.value = err.message
  }
}

async function disconnect() {
  const id = session.value?.sessionId
  stopStats()
  stats.value = null
  folderPath.value = ''
  fullscreen.value = false
  destroyTerm()
  session.value = null
  pane.value = 'term'
  if (!id || id === 'demo' || isDemo()) return
  try {
    await api('/api/remote/sessions/' + id, { method: 'DELETE' })
  } catch { /* 会话可能已经超时 */ }
}

function closeSocket() {
  const ws = term.socket
  term.socket = null
  if (ws) {
    ws.onopen = null
    ws.onmessage = null
    ws.onclose = null
    ws.close()
  }
}

function destroyTerm() {
  closeSocket()
  term.observer?.disconnect()
  term.term?.dispose()
  term.term = null
  term.fit = null
  term.observer = null
}

function toggleSide() {
  sideOpen.value = !sideOpen.value
  localStorage.setItem('nwatch_remote_side', sideOpen.value ? '1' : '0')
  nextTick(() => term.fit?.fit())
}

function toggleFull() {
  fullscreen.value = !fullscreen.value
  nextTick(() => term.fit?.fit())
}

function onKeydown(event) {
  if (event.key !== 'Escape' || !fullscreen.value) return
  if (hostForm.value || keyOpen.value || ask.value) return
  fullscreen.value = false
  nextTick(() => term.fit?.fit())
}

function tone(value) {
  const n = Number(value) || 0
  if (n >= 90) return 'bad'
  if (n >= 70) return 'warn'
  return ''
}

function uptimeText(sec) {
  const n = Math.floor(Number(sec) || 0)
  const days = Math.floor(n / 86400)
  const hours = Math.floor((n % 86400) / 3600)
  const minutes = Math.floor((n % 3600) / 60)
  if (days) return `${days} 天 ${hours} 小时`
  if (hours) return `${hours} 小时 ${minutes} 分钟`
  return `${minutes} 分钟`
}

function showDemoStats() {
  stats.value = {
    hostname: 'demo',
    cpuCount: 4,
    cpuPercent: 18.4,
    memPercent: 46.2,
    memUsed: 7.4e9,
    memTotal: 16e9,
    swapTotal: 0,
    swapPercent: 0,
    load1: 0.42,
    load5: 0.38,
    load15: 0.31,
    uptime: 86400 * 3 + 3600,
    disks: [
      { path: '/', fsType: 'ext4', used: 48e9, total: 80e9, percent: 61 },
      { path: '/data', fsType: 'xfs', used: 120e9, total: 400e9, percent: 30 },
    ],
    processes: [
      { pid: 1, user: 'root', name: 'systemd', cpuPercent: 0.1, memPercent: 0.4, memBytes: 12e6 },
      { pid: 842, user: 'ops', name: 'sshd', cpuPercent: 0.4, memPercent: 0.8, memBytes: 18e6 },
    ],
  }
  statsError.value = ''
}

function startStats() {
  stopStats()
  pullStats()
  statsTimer = window.setInterval(pullStats, 4000)
}

function stopStats() {
  if (statsTimer) window.clearInterval(statsTimer)
  statsTimer = 0
}

async function pullStats() {
  if (disposed || !session.value || session.value.sessionId === 'demo' || statsBusy) return
  statsBusy = true
  try {
    const data = await api('/api/remote/sessions/' + session.value.sessionId + '/stats')
    if (session.value) {
      stats.value = data
      statsError.value = ''
    }
  } catch (err) {
    statsError.value = err.message
  } finally {
    statsBusy = false
  }
}

async function openCurrentFolder() {
  if (!session.value) return
  if (isDemo() || session.value.sessionId === 'demo') {
    folderPath.value = '/home'
    folderToken.value += 1
    pane.value = 'files'
    return
  }
  error.value = ''
  try {
    const data = await api('/api/remote/sessions/' + session.value.sessionId + '/cwd')
    folderPath.value = data.path || '/'
    folderToken.value += 1
    pane.value = 'files'
  } catch (err) {
    error.value = err.message
  }
}

async function onKeyFile(event) {
  const file = event.target.files?.[0]
  event.target.value = ''
  if (!file) return
  if (file.size > 64 * 1024) {
    dialogError.value = '私钥文件过大'
    return
  }
  const text = await file.text()
  if (!/PRIVATE KEY|OPENSSH PRIVATE/.test(text)) {
    dialogError.value = '请上传 OpenSSH 或 PEM 私钥文件'
    return
  }
  keyForm.value.privateKey = text
  keyFileName.value = file.name
  if (!keyForm.value.name.trim()) {
    keyForm.value.name = file.name.replace(/\.(pem|key)$/i, '')
  }
  dialogError.value = ''
}

async function showTerm() {
  pane.value = 'term'
  await nextTick()
  term.fit?.fit()
  term.term?.focus()
}

async function addKey() {
  if (isDemo()) {
    notice.value = '演示模式不会保存证书'
    return
  }
  dialogError.value = ''
  busy.value = true
  try {
    const created = await api('/api/remote/keys', {
      method: 'POST',
      body: { name: keyForm.value.name, privateKey: keyForm.value.privateKey, passphrase: keyForm.value.passphrase },
    })
    keyForm.value = { name: '', privateKey: '', passphrase: '' }
    keyFileName.value = ''
    selectedKey.value = created
    await load()
    notice.value = '已添加证书。列表不显示私钥。'
  } catch (err) {
    dialogError.value = err.message
  } finally {
    busy.value = false
  }
}

async function generateKey(type) {
  if (!keyForm.value.name.trim()) {
    dialogError.value = '请先填写证书名称'
    return
  }
  if (isDemo()) {
    notice.value = '演示模式不会生成证书'
    return
  }
  dialogError.value = ''
  busy.value = true
  try {
    const created = await api('/api/remote/keys/generate', { method: 'POST', body: { name: keyForm.value.name, type } })
    selectedKey.value = created
    exported.value = ''
    keyForm.value.privateKey = ''
    await load()
    notice.value = '已生成证书。需要备份私钥时点导出，之后仍可导出。'
  } catch (err) {
    dialogError.value = err.message
  } finally {
    busy.value = false
  }
}

async function exportKey(item) {
  if (isDemo()) {
    exported.value = '演示模式不导出私钥'
    return
  }
  try {
    const data = await api('/api/remote/keys/' + item.id + '/export', { method: 'POST', body: {} })
    selectedKey.value = item
    exported.value = data.privateKey || ''
  } catch (err) {
    dialogError.value = err.message
  }
}

async function removeKey(item) {
  if (!window.confirm(`删除证书「${item.name}」？`)) return
  if (isDemo()) {
    keys.value = keys.value.filter((row) => row.id !== item.id)
    return
  }
  try {
    await api('/api/remote/keys/' + item.id, { method: 'DELETE' })
    if (selectedKey.value?.id === item.id) selectedKey.value = null
    exported.value = ''
    await load()
  } catch (err) {
    dialogError.value = err.message
  }
}
</script>
