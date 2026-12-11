<template>
  <div class="rt-page" :class="{ full: fullscreen }">
    <div v-if="error" class="alert-strip"><Icon name="alert" /> {{ error }}</div>
    <div v-if="notice" class="card card-pad">{{ notice }}</div>
    <div class="rt-board" :class="{ 'side-off': !sideOpen }">
      <template v-if="sideOpen">
        <div class="rt-side-head">
          <span>主机列表</span>
          <div class="rt-side-tools">
            <button v-if="canWrite" type="button" class="rt-mini" title="证书管理" @click="keyOpen = true">证书</button>
            <button v-if="canWrite" type="button" class="rt-mini primary" title="新建会话" @click="openHost()">新建</button>
            <button type="button" class="rt-fold" aria-label="收起主机列表" @click="toggleSide">
            <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M9 3.5 5 8l4 4.5M13 3.5 9 8l4 4.5" /></svg>
            </button>
          </div>
        </div>
        <label class="rt-search">
          <Icon name="search" />
          <input v-model="keyword" placeholder="搜索主机" aria-label="搜索主机" />
        </label>
        <div class="rt-hosts">
          <div v-if="canWrite" class="rt-io">
            <button type="button" title="导出主机列表，文件包含登录密码" @click="exportHosts">导出</button>
            <button type="button" title="按名称新建或更新，不会删除现有主机" @click="hostFile.click()">导入</button>
            <input ref="hostFile" type="file" accept="application/json,.json" hidden @change="importHosts" />
          </div>
          <div v-for="item in filtered" :key="item.id" class="rt-host" :class="{ on: selectedId === item.id }">
            <button type="button" class="rt-host-main" title="双击打开连接" @click="pickHost(item)" @dblclick="openByHost(item)">
              <i class="rt-badge" :style="{ background: badgeColor(item) }">{{ hostBadge(item.name) }}</i>
              <span class="rt-host-text">
                <b>{{ item.name }}</b>
                <small>{{ hostLine(item) }}</small>
              </span>
            </button>
            <button type="button" class="rt-more" aria-label="主机操作" @click.stop="toggleHostMenu(item, $event)">
              <svg width="16" height="16" viewBox="0 0 16 16" aria-hidden="true"><circle cx="8" cy="3.2" r="1.15" fill="currentColor" /><circle cx="8" cy="8" r="1.15" fill="currentColor" /><circle cx="8" cy="12.8" r="1.15" fill="currentColor" /></svg>
            </button>
            <div v-if="menuHost === item.id" class="rt-pop" :style="{ top: menuPos.top + 'px', left: menuPos.left + 'px' }" @click.stop>
              <button v-if="canUse" type="button" @click="connectHost(item, {}, true)">新开标签</button>
              <button v-if="canUse && hostHasSession(item)" type="button" @click="focusHost(item); openCurrentFolder()">当前目录</button>
              <button v-if="canUse && hostHasSession(item)" type="button" @click="focusHost(item); toggleFull()">{{ fullscreen ? '退出全屏' : '全屏' }}</button>
              <button v-if="canUse && hostHasSession(item)" type="button" @click="focusHost(item); reconnect()">重新连接</button>
              <button v-if="canWrite" type="button" @click="menuHost = null; openHost(item)">编辑</button>
              <button v-if="canWrite" type="button" class="danger" @click="menuHost = null; removeHost(item)">删除</button>
            </div>
          </div>
          <p v-if="!filtered.length" class="empty">{{ hosts.length ? '没有匹配的主机' : '还没有主机' }}</p>
        </div>
      </template>
      <div v-else class="rt-rail">
        <button v-if="canWrite" type="button" class="rt-rail-tool" title="证书管理" @click="keyOpen = true">证</button>
        <button v-if="canWrite" type="button" class="rt-rail-tool primary" title="新建会话" @click="openHost()">+</button>
        <button type="button" class="rt-fold" aria-label="展开主机列表" @click="toggleSide">
          <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M6 3.5 10 8 6 12.5M12.5 3.5v9" /></svg>
        </button>
        <button v-for="item in filtered" :key="item.id" type="button" class="rt-rail-btn" :class="{ on: selectedId === item.id }" :title="item.name + '，双击打开连接'" @click="pickHost(item)" @dblclick="openByHost(item)">
          <i class="rt-badge" :style="{ background: badgeColor(item) }">{{ hostBadge(item.name) }}</i>
        </button>
      </div>
      <div v-if="!tabs.length" class="rt-empty">双击左侧主机打开连接。第一次连接时会核对主机密钥指纹。</div>
      <template v-else>
        <div class="rt-tabs">
          <div v-for="tab in tabs" :key="tab.id" class="rt-tab" :class="{ on: tab.id === activeId }">
            <button type="button" @click="activate(tab.id)">
              <i class="rt-dot" :class="tab.id === activeId ? (tab.status === 'closed' ? 'bad' : 'live') : ''"></i>
              <span>{{ tab.title }}</span>
            </button>
            <button type="button" class="rt-x" aria-label="关闭会话" @click="closeTab(tab.id)">×</button>
          </div>
          <button type="button" class="rt-add" aria-label="再开一个会话" @click="addTab">+</button>
        </div>
        <div v-if="active" class="rt-sub">
          <button type="button" class="mode" :class="{ on: active.pane === 'term' }" @click="setPane('term')">终端</button>
          <button type="button" class="mode" :class="{ on: active.pane === 'files' }" @click="setPane('files')">文件</button>
          <button type="button" class="mode" :class="{ on: active.pane === 'monitor' }" @click="setPane('monitor')">进程</button>
          <div class="rt-meta">
            <span>{{ active.username }}@{{ active.host }}:{{ active.port }}</span>
            <template v-if="active.stats && !active.stats.message">
              <span class="rt-bar">|</span>
              <span>CPU {{ Number(active.stats.cpuPercent || 0).toFixed(0) }}%</span>
              <span>·</span>
              <span>内存 {{ memShort(active.stats) }}</span>
            </template>
            <button v-if="showFull" type="button" class="rt-full" @click="toggleFull()">
              <svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M3 6.5V3h3.5M13 6.5V3H9.5M3 9.5V13h3.5M13 9.5V13H9.5" /></svg>
              {{ fullscreen ? '退出全屏' : '全屏' }}
            </button>
          </div>
        </div>
        <div class="rt-stage">
            <div v-for="tab in tabs" v-show="active && tab.id === active.id && active.pane === 'term'" :id="'remote-term-' + tab.id" :key="'term-' + tab.id" class="term-host rt-term"></div>
            <Files v-if="active && active.pane === 'files' && active.session" :key="active.session.sessionId + ':' + active.folderToken" embedded write-perm="remote.use" :api-base="filesBase" :initial-path="active.folderPath" />
            <div v-if="active && active.pane === 'monitor'" class="rt-proc">
              <p v-if="active.statsError" class="error">{{ active.statsError }}</p>
              <p v-else-if="!active.stats" class="empty">正在读取这台主机的进程…</p>
              <template v-else>
                <p v-if="active.stats.message" class="demo-note">{{ active.stats.message }}</p>
                <div class="meters">
                  <div class="card meter">
                    <div class="label"><Icon name="cpu" /> CPU</div>
                    <div class="value">{{ Number(active.stats.cpuPercent || 0).toFixed(1) }}<small>%</small></div>
                    <div class="meta">{{ active.stats.cpuCount || 1 }} 核 · 负载 {{ Number(active.stats.load1 || 0).toFixed(2) }} / {{ Number(active.stats.load5 || 0).toFixed(2) }} / {{ Number(active.stats.load15 || 0).toFixed(2) }}</div>
                    <span class="bar" :class="tone(active.stats.cpuPercent)"><i :style="{ width: Math.min(active.stats.cpuPercent || 0, 100) + '%' }"></i></span>
                  </div>
                  <div class="card meter">
                    <div class="label"><Icon name="mem" /> 内存</div>
                    <div class="value">{{ Number(active.stats.memPercent || 0).toFixed(1) }}<small>%</small></div>
                    <div class="meta">{{ bytes(active.stats.memUsed) }} / {{ bytes(active.stats.memTotal) }}<template v-if="active.stats.swapTotal"> · 交换 {{ Number(active.stats.swapPercent || 0).toFixed(1) }}%</template></div>
                    <span class="bar" :class="tone(active.stats.memPercent)"><i :style="{ width: Math.min(active.stats.memPercent || 0, 100) + '%' }"></i></span>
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
                      <tr v-for="disk in active.stats.disks || []" :key="disk.path">
                        <td>{{ disk.path }}</td>
                        <td>{{ disk.fsType || '-' }}</td>
                        <td>{{ bytes(disk.used) }}</td>
                        <td>{{ bytes(disk.total) }}</td>
                        <td><span class="bar" :class="tone(disk.percent)"><i :style="{ width: Math.min(disk.percent || 0, 100) + '%' }"></i></span><span class="pct">{{ Number(disk.percent || 0).toFixed(1) }}%</span></td>
                      </tr>
                      <tr v-if="!(active.stats.disks || []).length"><td colspan="5" class="empty">没有读到磁盘</td></tr>
                    </tbody>
                  </table>
                </div>
                <div class="card table-wrap">
                  <div class="card-title" style="padding:14px 16px 0">
                    <div>
                      <h2>进程</h2>
                      <p>{{ active.stats.hostname || active.host }} · 已运行 {{ uptimeText(active.stats.uptime) }} · 每 4 秒刷新</p>
                    </div>
                  </div>
                  <table>
                    <thead><tr><th>PID</th><th>用户</th><th>进程</th><th>CPU</th><th>内存</th></tr></thead>
                    <tbody>
                      <tr v-for="row in active.stats.processes || []" :key="row.pid">
                        <td class="pct">{{ row.pid }}</td>
                        <td>{{ row.user || '-' }}</td>
                        <td>{{ row.name || '-' }}</td>
                        <td class="pct">{{ Number(row.cpuPercent || 0).toFixed(1) }}%</td>
                        <td class="pct">{{ bytes(row.memBytes) }} · {{ Number(row.memPercent || 0).toFixed(1) }}%</td>
                      </tr>
                      <tr v-if="!(active.stats.processes || []).length"><td colspan="5" class="empty">没有读到进程</td></tr>
                    </tbody>
                  </table>
                </div>
              </template>
            </div>
          </div>
        </template>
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
      <form class="modal stack" role="dialog" aria-modal="true" aria-label="输入密码" @submit.prevent="connectHost(ask.host, { password: ask.password }, ask.forceNew)">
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
          <button class="btn primary" type="button" @click="connectHost(ask.host, { password: ask.password, acceptHostKey: true }, ask.forceNew)">信任并连接</button>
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
            <div class="rt-upload">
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
import { computed, nextTick, onActivated, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import '@xterm/xterm/css/xterm.css'
import Files from './Files.vue'
import Icon from '../components/Icon.vue'
import { api, download } from '../api'
import { bytes, isDemo } from '../format'
import { can } from '../session'

defineOptions({ name: 'Remote' })

const hosts = ref([])
const keys = ref([])
const keyword = ref('')
const error = ref('')
const notice = ref('')
const loading = ref(false)
const busy = ref(false)
const dialogError = ref('')
const tabs = ref([])
const activeId = ref(0)
const menuHost = ref(null)
const menuPos = ref({ top: 0, left: 0 })
const hostForm = ref(null)
const keyOpen = ref(false)
const keyForm = ref({ name: '', privateKey: '', passphrase: '' })
const selectedKey = ref(null)
const exported = ref('')
const ask = ref(null)
const sideOpen = ref(localStorage.getItem('nwatch_remote_side') !== '0')
const fullscreen = ref(false)
const selectedId = ref(0)
const keyFile = ref(null)
const keyFileName = ref('')
const hostFile = ref(null)
let statsTimer = 0
let statsBusy = false
let tabSeq = 0

const terms = new Map()
let disposed = false

const canWrite = computed(() => isDemo() || can('remote.write'))
const canUse = computed(() => isDemo() || can('remote.use'))
const filtered = computed(() => {
  const q = keyword.value.trim().toLowerCase()
  return hosts.value.filter((item) => !q || [item.name, item.host, item.username, item.keyName].join(' ').toLowerCase().includes(q))
})
const active = computed(() => tabs.value.find((tab) => tab.id === activeId.value) || null)
const showFull = computed(() => fullscreen.value || active.value?.pane === 'term' || active.value?.pane === 'files')
const filesBase = computed(() => (active.value?.session ? `/api/remote/sessions/${active.value.session.sessionId}/files` : '/api/files'))
const rootDisk = computed(() => {
  const disks = active.value?.stats?.disks || []
  return disks.find((item) => item.path === '/') || disks[0] || { path: '/', percent: 0, used: 0, total: 0 }
})

watch(activeId, async () => {
  await nextTick()
  fitTab(activeId.value)
})

onMounted(() => {
  window.addEventListener('keydown', onKeydown)
  window.addEventListener('click', closeMenus)
  document.addEventListener('visibilitychange', onVisible)
  load()
  startStats()
})
onActivated(() => wakeActive())
onBeforeUnmount(() => {
  disposed = true
  window.removeEventListener('keydown', onKeydown)
  window.removeEventListener('click', closeMenus)
  document.removeEventListener('visibilitychange', onVisible)
  stopStats()
  for (const tab of tabs.value) destroyTerm(tab.id)
})

function hostExchange(item, withSecret) {
  return {
    name: item.name,
    host: item.host,
    port: item.port,
    username: item.username,
    authMode: item.authMode,
    password: withSecret ? (item.password || '') : '',
    keyName: item.keyName || '',
    hostKey: item.hostKey || '',
    hostKeyType: item.hostKeyType || '',
  }
}

function saveHostFile(text, filename) {
  const blob = new Blob([text], { type: 'application/json' })
  const link = document.createElement('a')
  link.href = URL.createObjectURL(blob)
  link.download = filename
  link.click()
  URL.revokeObjectURL(link.href)
}

async function exportHosts() {
  error.value = ''
  if (isDemo()) {
    const file = { version: 1, hosts: hosts.value.map((item) => hostExchange(item, false)) }
    saveHostFile(JSON.stringify(file, null, 2) + '\n', 'nwatch-remote-hosts.json')
    notice.value = '已导出主机列表。演示模式的文件不含密码。'
    return
  }
  try {
    await download('/api/remote/hosts/export', 'nwatch-remote-hosts.json')
    notice.value = '已导出主机列表。文件包含登录密码，请妥善保存。'
  } catch (err) {
    error.value = err.message
  }
}

async function importHosts(event) {
  const file = event.target.files?.[0]
  event.target.value = ''
  if (!file) return
  let parsed
  try {
    parsed = JSON.parse(await file.text())
  } catch {
    error.value = '导入文件不是主机列表'
    return
  }
  if (!window.confirm('按文件新建或更新同名主机？不会删除文件里没有的主机。')) return
  error.value = ''
  if (isDemo()) {
    const result = applyDemoHosts(parsed)
    if (!result) return
    notice.value = importText(result)
    return
  }
  try {
    const data = await api('/api/remote/hosts/import', { method: 'POST', body: parsed })
    notice.value = importText(data)
    await load()
  } catch (err) {
    error.value = err.message
  }
}

function importText(data) {
  const created = Number(data?.created) || 0
  const updated = Number(data?.updated) || 0
  const notes = Array.isArray(data?.notes) ? data.notes.filter(Boolean) : []
  const summary = `已导入主机：新建 ${created}，更新 ${updated}`
  return notes.length ? `${summary}。${notes.join('；')}` : summary
}

function applyDemoHosts(file) {
  if (!file || file.version !== 1 || !Array.isArray(file.hosts) || !file.hosts.length) {
    error.value = '导入文件不是主机列表'
    return null
  }
  const seen = new Set()
  let created = 0
  let updated = 0
  const notes = []
  const next = hosts.value.slice()
  for (const item of file.hosts) {
    const name = String(item?.name || '').trim()
    if (!name || seen.has(name)) {
      error.value = name ? `文件里有重复的主机名称「${name}」` : '导入文件不是主机列表'
      return null
    }
    seen.add(name)
    const row = {
      name,
      host: String(item.host || '').trim(),
      port: Number(item.port) || 22,
      username: String(item.username || '').trim(),
      authMode: item.authMode === 'key' ? 'key' : 'password',
      hasPassword: !!item.password,
      keyName: item.keyName || '',
      keyId: 0,
      hostKey: item.hostKey || '',
      hostKeyType: item.hostKeyType || '',
    }
    if (row.authMode === 'key') {
      const key = keys.value.find((entry) => entry.name === row.keyName)
      if (key) row.keyId = key.id
      else if (row.keyName) notes.push(`${name} 没有找到证书「${row.keyName}」，导入后需要重新选择`)
    }
    const index = next.findIndex((entry) => entry.name === name)
    if (index >= 0) {
      next[index] = { ...next[index], ...row }
      updated += 1
    } else {
      next.push({ id: Date.now() + created + 1, ...row })
      created += 1
    }
  }
  hosts.value = next
  return { created, updated, notes }
}

function onVisible() {
  if (!document.hidden) wakeActive()
}

function wakeActive() {
  const id = activeId.value
  if (!id) return
  nextTick(() => {
    fitTab(id)
    terms.get(id)?.term?.focus()
    const tab = tabById(id)
    const slot = terms.get(id)
    if (!tab || tab.pane !== 'term' || tab.status !== 'connected') return
    if (!slot?.socket || slot.socket.readyState !== WebSocket.OPEN) resumeSocket(id)
  })
}

async function load() {
  if (isDemo()) {
    hosts.value = [
      { id: 1, name: '腾讯4g', host: '192.0.2.10', port: 22, username: 'ubuntu', authMode: 'password', hasPassword: true, hostKey: 'SHA256:demo' },
      { id: 2, name: '公司四川', host: '192.0.2.20', port: 22, username: 'ubuntu', authMode: 'password', hasPassword: true, hostKey: '' },
      { id: 3, name: '公司185', host: '192.0.2.185', port: 22, username: 'ubuntu', authMode: 'key', keyName: '运维证书', hostKey: 'SHA256:demo', hasPassword: false },
      { id: 4, name: '公司165', host: '192.0.2.165', port: 22, username: 'ubuntu', authMode: 'password', hasPassword: true, hostKey: '' },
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
    for (const tab of tabs.value.filter((row) => row.hostId === item.id)) await closeTab(tab.id)
    await load()
  } catch (err) {
    error.value = err.message
  }
}

const badgePalette = ['#12b981', '#f59e0b', '#3b82f6', '#94a3b8', '#8b5cf6', '#14b8a6', '#f97316', '#6366f1']

function hostBadge(name) {
  const text = String(name || '').trim()
  const digits = text.match(/(\d{2,4})$/)
  if (digits) return digits[1]
  const rest = text.replace(/^公司/, '')
  if (rest !== text && rest) return rest.slice(-1)
  return text.slice(0, 1) || '?'
}

function badgeColor(item) {
  const n = Math.abs(Number(item?.id) || 1)
  return badgePalette[(n - 1) % badgePalette.length]
}

function hostLine(item) {
  if (!item) return ''
  const port = Number(item.port) || 22
  return port === 22 ? item.host : `${item.host}:${port}`
}

function closeMenus() {
  menuHost.value = null
}

function toggleHostMenu(item, event) {
  if (menuHost.value === item.id) {
    menuHost.value = null
    return
  }
  const rect = event.currentTarget.getBoundingClientRect()
  const width = 148
  menuPos.value = {
    top: rect.bottom + 6,
    left: Math.min(Math.max(8, rect.right - width), window.innerWidth - width - 8),
  }
  menuHost.value = item.id
}

function hostHasSession(item) {
  return tabs.value.some((tab) => tab.hostId === item.id && tab.status !== 'closed')
}

function focusHost(item) {
  const current = tabs.value.find((tab) => tab.hostId === item.id && tab.id === activeId.value && tab.status !== 'closed')
  const tab = current || tabs.value.find((row) => row.hostId === item.id && row.status !== 'closed')
  if (tab) activeId.value = tab.id
  menuHost.value = null
}

function pickHost(host) {
  selectedId.value = host.id
  menuHost.value = null
}

function openByHost(host) {
  pickHost(host)
  const existing = tabs.value.find((tab) => tab.hostId === host.id && tab.status !== 'closed')
  if (existing) {
    activate(existing.id)
    return
  }
  connectHost(host)
}

function addTab() {
  const host = hosts.value.find((item) => item.id === active.value?.hostId)
  if (host) connectHost(host, {}, true)
  else openHost()
}

function activate(id) {
  activeId.value = id
  const tab = tabById(id)
  if (tab) selectedId.value = tab.hostId
  nextTick(() => fitTab(id))
}

function setPane(pane) {
  const tab = active.value
  if (!tab) return
  tab.pane = pane
  if (pane === 'monitor' && (isDemo() || tab.status === 'demo')) showDemoStats(tab)
  if (pane === 'term') wakeActive()
}

function tabById(id) {
  return tabs.value.find((tab) => tab.id === id)
}

function createTab(host) {
  const count = tabs.value.filter((tab) => tab.hostId === host.id).length
  const id = ++tabSeq
  tabs.value.push({
    id,
    hostId: host.id,
    title: count ? `${host.name} (${count + 1})` : host.name,
    name: host.name,
    host: host.host,
    port: host.port,
    username: host.username,
    status: 'connecting',
    pane: 'term',
    session: null,
    stats: null,
    statsError: '',
    folderPath: '',
    folderToken: 0,
  })
  activeId.value = id
  return id
}

async function connectHost(host, extra = {}, forceNew = false) {
  menuHost.value = null
  if (!host || !canUse.value) return
  if (!forceNew && !extra.password && !extra.acceptHostKey) {
    const existing = tabs.value.find((tab) => tab.hostId === host.id && tab.status !== 'closed')
    if (existing) {
      activate(existing.id)
      return
    }
  }
  if (isDemo()) {
    ask.value = null
    await openSession({
      status: 'connected',
      sessionId: 'demo-' + host.id + '-' + Date.now(),
      hostId: host.id,
      name: host.name,
      host: host.host,
      port: host.port,
      username: host.username,
      ticket: '',
    }, host)
    return
  }
  if (host.authMode === 'password' && !host.hasPassword && !extra.password) {
    ask.value = { mode: 'password', host, password: '', forceNew }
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
        forceNew,
        fingerprint: data.fingerprint,
        keyType: data.keyType,
        changed: !!data.changed,
      }
      return
    }
    ask.value = null
    await openSession(data, host)
    await load()
  } catch (err) {
    error.value = err.message
  }
}

async function openSession(data, host) {
  const source = host || data
  const id = createTab({
    id: data.hostId || source.id,
    name: data.name || source.name,
    host: data.host || source.host,
    port: data.port || source.port,
    username: data.username || source.username,
  })
  const tab = tabById(id)
  if (!tab) return
  tab.session = data
  tab.status = isDemo() || String(data.sessionId || '').startsWith('demo') ? 'demo' : 'connected'
  await nextTick()
  if (disposed) return
  mountTerm(id)
  if (tab.status === 'demo') {
    terms.get(id)?.term?.writeln('演示模式不会连接远程主机。')
    terms.get(id)?.term?.writeln('登录后可以同时打开多台主机，切换终端、文件和进程。')
    showDemoStats(tab)
    return
  }
  await openSocket(id, data.ticket)
  pullStats()
}

function mountTerm(id) {
  const el = document.getElementById('remote-term-' + id)
  if (!el) return
  destroyTerm(id)
  const view = new Terminal({
    cursorBlink: true,
    fontSize: 14,
    lineHeight: 1.2,
    fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace',
    theme: {
      background: '#111111',
      foreground: '#e6edf3',
      cursor: '#3dd68c',
      cursorAccent: '#111111',
      selectionBackground: 'rgba(61, 214, 140, 0.28)',
      green: '#3dd68c',
      blue: '#59a6ff',
    },
    scrollback: 5000,
  })
  const fit = new FitAddon()
  view.loadAddon(fit)
  view.open(el)
  fit.fit()
  const slot = { term: view, fit, socket: null, observer: null }
  view.onData((chunk) => {
    if (slot.socket && slot.socket.readyState === WebSocket.OPEN) {
      slot.socket.send(new TextEncoder().encode(chunk))
    }
  })
  const observer = new ResizeObserver(() => fitTab(id))
  observer.observe(el)
  slot.observer = observer
  terms.set(id, slot)
  if (activeId.value === id) view.focus()
}

function fitTab(id) {
  const slot = terms.get(id)
  const el = document.getElementById('remote-term-' + id)
  if (!slot || activeId.value !== id || document.hidden || !el || el.clientWidth < 40 || el.clientHeight < 40) return
  slot.fit?.fit()
  const view = slot.term
  if (view && slot.socket?.readyState === WebSocket.OPEN && view.cols >= 20 && view.rows >= 5) {
    slot.socket.send(JSON.stringify({ type: 'resize', cols: view.cols, rows: view.rows }))
  }
}

function wsURL(ticket, slot) {
  const proto = location.protocol === 'https:' ? 'wss:' : 'ws:'
  const query = new URLSearchParams({
    ticket,
    cols: String(slot?.term?.cols || 80),
    rows: String(slot?.term?.rows || 24),
  })
  return `${proto}//${location.host}/api/remote/ws?${query}`
}

async function openSocket(id, ticket) {
  const slot = terms.get(id)
  if (!ticket || disposed || !slot) return
  closeSocket(id)
  const ws = new WebSocket(wsURL(ticket, slot))
  slot.socket = ws
  ws.binaryType = 'arraybuffer'
  ws.onopen = () => {
    slot.retries = 0
    fitTab(id)
  }
  ws.onmessage = (ev) => {
    if (slot.socket !== ws || !slot.term) return
    if (typeof ev.data === 'string') {
      let msg
      try { msg = JSON.parse(ev.data) } catch { return }
      if (msg.type === 'exit' || msg.type === 'error') {
        const text = msg.message || '会话已结束'
        slot.term.write(`\r\n\x1b[90m${text}\x1b[0m\r\n`)
        const tab = tabById(id)
        if (tab) tab.status = 'closed'
      }
      return
    }
    slot.term.write(new Uint8Array(ev.data))
  }
  ws.onclose = () => {
    if (slot.socket !== ws) return
    slot.socket = null
    if (disposed) return
    const tab = tabById(id)
    if (!tab || tab.status === 'closed' || tab.status === 'demo') return
    slot.retries = (slot.retries || 0) + 1
    if (slot.retries > 5) {
      tab.status = 'closed'
      slot.term?.write('\r\n\x1b[90m终端连接已断开\x1b[0m\r\n')
      return
    }
    window.setTimeout(() => resumeSocket(id), 400)
  }
}

async function resumeSocket(id) {
  const tab = tabById(id)
  const slot = terms.get(id)
  if (!tab?.session || disposed || !slot || slot.resuming || isDemo() || String(tab.session.sessionId || '').startsWith('demo')) return
  if (slot.socket && (slot.socket.readyState === WebSocket.OPEN || slot.socket.readyState === WebSocket.CONNECTING)) return
  slot.resuming = true
  tab.status = 'connecting'
  try {
    const data = await api('/api/remote/sessions/' + tab.session.sessionId + '/ticket', { method: 'POST', body: {} })
    if (disposed || !tabById(id)) return
    closeSocket(id)
    await openSocket(id, data.ticket)
    tab.status = 'connected'
  } catch (err) {
    tab.status = 'closed'
    error.value = err.message
    slot.term?.write(`\r\n\x1b[90m${err.message || '会话已断开'}\x1b[0m\r\n`)
  } finally {
    slot.resuming = false
  }
}

async function reconnect() {
  const tab = active.value
  if (!tab?.session || isDemo() || String(tab.session.sessionId || '').startsWith('demo')) return
  try {
    const data = await api('/api/remote/sessions/' + tab.session.sessionId + '/ticket', { method: 'POST', body: {} })
    closeSocket(tab.id)
    await openSocket(tab.id, data.ticket)
    tab.status = 'connected'
  } catch (err) {
    error.value = err.message
  }
}

async function closeTab(id) {
  const tab = tabById(id)
  const sessionId = tab?.session?.sessionId
  destroyTerm(id)
  tabs.value = tabs.value.filter((item) => item.id !== id)
  if (activeId.value === id) activeId.value = tabs.value.at(-1)?.id || 0
  if (!sessionId || String(sessionId).startsWith('demo') || isDemo()) return
  try {
    await api('/api/remote/sessions/' + sessionId, { method: 'DELETE' })
  } catch { /* 会话可能已经超时 */ }
}

function closeSocket(id) {
  const slot = terms.get(id)
  const ws = slot?.socket
  if (slot) slot.socket = null
  if (ws) {
    ws.onopen = null
    ws.onmessage = null
    ws.onclose = null
    ws.close()
  }
}

function destroyTerm(id) {
  closeSocket(id)
  const slot = terms.get(id)
  if (!slot) return
  slot.observer?.disconnect()
  slot.term?.dispose()
  terms.delete(id)
}

function toggleSide() {
  sideOpen.value = !sideOpen.value
  localStorage.setItem('nwatch_remote_side', sideOpen.value ? '1' : '0')
  nextTick(() => fitTab(activeId.value))
}

function toggleFull() {
  fullscreen.value = !fullscreen.value
  nextTick(() => fitTab(activeId.value))
}

function onKeydown(event) {
  if (event.key !== 'Escape' || !fullscreen.value) return
  if (hostForm.value || keyOpen.value || ask.value) return
  fullscreen.value = false
  nextTick(() => fitTab(activeId.value))
}

function memShort(stats) {
  const used = Number(stats?.memUsed) || 0
  const total = Number(stats?.memTotal) || 0
  if (!total) return '-'
  const gb = 1024 * 1024 * 1024
  const trim = (n) => {
    const text = n.toFixed(1)
    return text.endsWith('.0') ? String(Math.round(n)) : text
  }
  if (total >= gb) return `${trim(used / gb)}/${trim(total / gb)} GB`
  return `${bytes(used)}/${bytes(total)}`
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

function showDemoStats(tab) {
  if (!tab) return
  tab.statsError = ''
  tab.stats = {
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
  const tab = active.value
  if (disposed || !tab || tab.status === 'demo' || !tab.session || String(tab.session.sessionId || '').startsWith('demo') || statsBusy) return
  statsBusy = true
  try {
    const data = await api('/api/remote/sessions/' + tab.session.sessionId + '/stats')
    if (tabById(tab.id)) {
      tab.stats = data
      tab.statsError = ''
    }
  } catch (err) {
    if (tabById(tab.id)) tab.statsError = err.message
  } finally {
    statsBusy = false
  }
}

async function openCurrentFolder() {
  const tab = active.value
  if (!tab) return
  if (isDemo() || String(tab.session?.sessionId || '').startsWith('demo')) {
    tab.folderPath = '/home'
    tab.folderToken += 1
    tab.pane = 'files'
    return
  }
  error.value = ''
  try {
    const data = await api('/api/remote/sessions/' + tab.session.sessionId + '/cwd')
    tab.folderPath = data.path || '/'
    tab.folderToken += 1
    tab.pane = 'files'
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
