<template>
  <div class="rt-page" :class="{ full: fullscreen, pure }">
    <div v-if="error" class="alert-strip"><Icon name="alert" /> {{ error }}</div>
    <div v-if="!enabled" class="alert-strip"><Icon name="alert" /> 远程桌面已关闭</div>
    <div v-if="notice" class="card card-pad">{{ notice }}</div>
    <div class="rt-board" :class="{ 'side-off': !sideOpen }">
      <template v-if="sideOpen">
        <div class="rt-side-head">
          <span>主机</span>
          <div class="rt-side-tools">
            <button v-if="canWrite" type="button" class="rt-mini primary" title="新建主机" @click="openHost()">新建</button>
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
            <button type="button" class="rt-host-main" title="双击打开远程桌面" @click="pickHost(item)" @dblclick="connectHost(item)">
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
              <button v-if="canUse && enabled" type="button" @click="connectHost(item, { newTab: true })">新开标签</button>
              <button v-if="canUse && hostTab(item)" type="button" @click="focusHost(item); toggleFull()">{{ fullscreen ? '退出全屏' : '全屏' }}</button>
              <button v-if="canUse && enabled && hostTab(item)" type="button" @click="reconnect(hostTab(item))">重新连接</button>
              <button v-if="canWrite" type="button" @click="menuHost = null; openHost(item)">编辑</button>
              <button v-if="canWrite" type="button" class="danger" @click="menuHost = null; removeHost(item)">删除</button>
            </div>
          </div>
          <p v-if="!filtered.length" class="empty">{{ hosts.length ? '没有匹配的主机' : '还没有主机' }}</p>
        </div>
      </template>
      <div v-else class="rt-rail">
        <button v-if="canWrite" type="button" class="rt-rail-tool primary" title="新建主机" @click="openHost()">+</button>
        <button type="button" class="rt-fold" aria-label="展开主机列表" @click="toggleSide">
          <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M6 3.5 10 8 6 12.5M12.5 3.5v9" /></svg>
        </button>
        <button v-for="item in filtered" :key="item.id" type="button" class="rt-rail-btn" :class="{ on: selectedId === item.id }" :title="item.name + '，双击打开远程桌面'" @click="pickHost(item)" @dblclick="connectHost(item)">
          <i class="rt-badge" :style="{ background: badgeColor(item) }">{{ hostBadge(item.name) }}</i>
        </button>
      </div>
      <div v-if="!tabs.length" class="rt-empty">
        <div>
          <p>双击左侧主机打开 Windows 桌面。</p>
          <p class="demo-note">主机需要开启远程桌面，账号要允许远程登录。按键按物理键位发送，中文请在 Windows 里打开输入法。</p>
          <p class="demo-note">连上之后可以和远程电脑互相复制粘贴文字，也可以上传文件、文件夹，下载远程电脑里复制的文件。</p>
          <label class="rd-size-line">分辨率
            <select v-model="sizeId" class="rd-size" aria-label="分辨率" @change="saveSize">
              <option v-for="item in sizes" :key="item.id" :value="item.id">{{ item.label }}</option>
            </select>
          </label>
        </div>
      </div>
      <template v-else>
        <div class="rt-tabs">
          <div v-for="tab in tabs" :key="tab.id" class="rt-tab" :class="{ on: tab.id === activeId }">
            <button type="button" @click="activate(tab.id)">
              <i class="rt-dot" :class="tab.id === activeId ? (tab.status === 'closed' ? 'bad' : 'live') : ''"></i>
              <span>{{ tab.title }}</span>
            </button>
            <button type="button" class="rt-x" aria-label="关闭会话" @click="closeTab(tab.id)">×</button>
          </div>
        </div>
        <div v-if="active" class="rt-sub">
          <button type="button" class="mode on">桌面</button>
          <button v-if="canUse && enabled && active.sessionId" type="button" class="mode" @click="sendCAD(active)">Ctrl+Alt+Del</button>
          <template v-if="canUse && active.status === 'connected'">
            <button v-if="active.files" type="button" class="mode" title="上传后在远程电脑里按 Ctrl+V 粘贴。也可以把文件拖到画面上" @click="pickFiles(false)">上传文件</button>
            <button v-if="active.files" type="button" class="mode" title="整个文件夹连同里面的目录一起上传" @click="pickFiles(true)">上传文件夹</button>
            <button v-if="active.clipboard" type="button" class="mode" title="查看远程电脑复制的文字，或把文字送过去" @click="openClip(active)">剪贴板</button>
          </template>
          <div class="rt-meta">
            <span>{{ who(active) }}</span>
            <span class="rt-bar">|</span>
            <span>{{ active.width }}×{{ active.height }}</span>
            <select v-model="sizeId" class="rd-size" aria-label="新连接的分辨率" title="重新连接时使用" @change="saveSize">
              <option v-for="item in sizes" :key="item.id" :value="item.id">{{ item.label }}</option>
            </select>
            <button type="button" class="rt-full" @click="toggleFull()">
              <svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M3 6.5V3h3.5M13 6.5V3H9.5M3 9.5V13h3.5M13 9.5V13H9.5" /></svg>
              {{ fullscreen ? '退出全屏' : '全屏' }}
            </button>
            <button v-if="active.status === 'connected'" type="button" class="rt-full" title="画面铺满整个屏幕。工具栏平时收起，鼠标移到屏幕顶部再显示" @click="enterPure">纯全屏</button>
          </div>
        </div>
        <div class="rt-stage" @mousemove="onStageMove">
          <div v-if="pure" class="rd-dock" :class="{ open: dockOpen }" @mouseenter="showDock" @mouseleave="hideDock">
            <div class="rd-dock-bar">
              <span class="rd-dock-name">{{ active?.title }}</span>
              <button v-if="canUse && enabled && active?.sessionId" type="button" @click="sendCAD(active)">Ctrl+Alt+Del</button>
              <template v-if="canUse && active?.status === 'connected'">
                <button v-if="active.files" type="button" @click="pickFiles(false)">上传文件</button>
                <button v-if="active.files" type="button" @click="pickFiles(true)">上传文件夹</button>
                <button v-if="active.clipboard" type="button" @click="openClip(active)">剪贴板</button>
              </template>
              <button type="button" @click="exitPure">退出纯全屏</button>
            </div>
          </div>
          <div v-if="active && active.status === 'connected' && (active.up || active.remote || active.note)" class="rd-bar">
            <div v-if="active.up && active.up.state === 'sending'" class="rd-bar-row">
              <span class="rd-pct">{{ upPercent(active.up) }}</span>
              <i><b :style="{ width: upPercent(active.up) }"></b></i>
              <span>正在上传 {{ active.up.done }}/{{ active.up.total }}，{{ bytes(active.up.sent) }} / {{ bytes(active.up.size) }}</span>
              <span class="rd-name">{{ active.up.label }}</span>
              <button type="button" class="rd-link" @click="cancelUpload(active)">取消</button>
            </div>
            <div v-else-if="active.up && active.up.state === 'ready'" class="rd-bar-row">
              <span>已放到远程剪贴板：{{ active.up.files }} 个文件，{{ bytes(active.up.size) }}。在远程电脑里打开要放的位置，按 Ctrl+V 粘贴。</span>
              <button type="button" class="rd-x" aria-label="关闭提示" @click="active.up = null">×</button>
            </div>
            <div v-else-if="active.up" class="rd-bar-row bad">
              <span>上传失败：{{ active.up.message }}</span>
              <button type="button" class="rd-x" aria-label="关闭提示" @click="active.up = null">×</button>
            </div>
            <div v-if="active.remote" class="rd-bar-row">
              <span>远程电脑复制了 {{ active.remote.count }} 个文件，{{ bytes(active.remote.size) }}</span>
              <template v-if="active.remote.items.length > 1">
                <button v-for="item in active.remote.items.slice(0, 4)" :key="item.index" type="button" class="rd-chip" :title="'只下载 ' + item.name" @click="downloadRemote(active, item.index)">{{ item.name }}{{ item.dir ? '/' : '' }}</button>
                <span v-if="active.remote.items.length > 4 || active.remote.more">…</span>
              </template>
              <button type="button" class="rd-go" @click="downloadRemote(active, -1)">{{ active.remote.items.length > 1 || active.remote.items[0]?.dir ? '打包下载' : '下载' }}</button>
              <button type="button" class="rd-x" aria-label="关闭提示" @click="active.remote = null">×</button>
            </div>
            <div v-if="active.note" class="rd-bar-row bad">
              <span>{{ active.note }}</span>
              <button type="button" class="rd-x" aria-label="关闭提示" @click="active.note = ''">×</button>
            </div>
          </div>
          <div v-for="tab in tabs" v-show="active && tab.id === active.id" :key="tab.id" class="rd-view" @dragenter="onDragEnter(tab, $event)" @dragover="onDragOver(tab, $event)" @dragleave="onDragLeave(tab)" @drop="onDrop(tab, $event)">
            <canvas v-show="tab.status === 'connected'" :id="'desktop-' + tab.id" :data-tab="tab.id" tabindex="0" @mousedown="onDown(tab, $event)" @mousemove="onMove(tab, $event)" @mouseup="onUp(tab, $event)" @contextmenu.prevent @wheel.prevent="onWheel(tab, $event)" @focus="pullLocal(tab)"></canvas>
            <p v-if="tab.status !== 'connected'" class="rd-mask">{{ tab.message || '正在连接…' }}</p>
            <p v-else-if="tab.dropping" class="rd-mask rd-drop">松开后上传。传完在远程电脑里按 Ctrl+V 粘贴。</p>
          </div>
        </div>
        <input ref="fileInput" type="file" multiple hidden @change="onPick(false, $event)" />
        <input ref="dirInput" type="file" multiple webkitdirectory directory hidden @change="onPick(true, $event)" />
      </template>
    </div>

    <div v-if="hostForm" class="modal-mask" @click.self="hostForm = null">
      <form class="modal wide stack" role="dialog" aria-modal="true" aria-label="远程桌面" @submit.prevent="saveHost">
        <h3>{{ hostForm.id ? '编辑主机' : '新建主机' }}</h3>
        <label class="field"><span>名称</span><input v-model="hostForm.name" class="text" required maxlength="80" /></label>
        <div class="form-grid">
          <label class="field"><span>主机</span><input v-model="hostForm.host" class="text" required placeholder="10.0.0.8 或主机名" /></label>
          <label class="field"><span>端口</span><input v-model.number="hostForm.port" class="text" type="number" min="1" max="65535" required /></label>
        </div>
        <div class="form-grid">
          <label class="field"><span>用户名</span><input v-model="hostForm.username" class="text" required maxlength="64" placeholder="administrator" /></label>
          <label class="field"><span>域</span><input v-model="hostForm.domain" class="text" maxlength="64" placeholder="本机账号留空" /></label>
        </div>
        <label class="field">
          <span>密码</span>
          <input v-model="hostForm.password" class="text" type="password" autocomplete="new-password" :placeholder="hostForm.id ? '留空则保持已保存的密码' : ''" />
        </label>
        <p v-if="dialogError" class="error">{{ dialogError }}</p>
        <div class="head-actions">
          <button class="btn ghost" type="button" @click="hostForm = null">取消</button>
          <button class="btn primary" :disabled="busy">保存</button>
        </div>
      </form>
    </div>

    <div v-if="clipDialog" class="modal-mask" @click.self="closeClip">
      <form class="modal wide stack" role="dialog" aria-modal="true" aria-label="剪贴板" @submit.prevent="sendClipText">
        <h3>剪贴板</h3>
        <p class="demo-note">远程电脑复制的文字会出现在这里。在画面里按 Ctrl+V 会先把本机复制的文字或文件送过去再粘贴；浏览器不允许自动读写剪贴板时，在这里手动处理。</p>
        <label class="field"><span>文字</span><textarea v-model="clipDialog.text" class="text rd-clip-text" rows="8" maxlength="500000"></textarea></label>
        <p v-if="dialogError" class="error">{{ dialogError }}</p>
        <div class="head-actions">
          <button class="btn ghost" type="button" @click="closeClip">关闭</button>
          <button class="btn ghost" type="button" :disabled="!clipDialog.text" @click="copyClipLocal">复制到本机</button>
          <button class="btn primary" :disabled="!clipDialog.text">发送到远程电脑</button>
        </div>
      </form>
    </div>

    <div v-if="ask" class="modal-mask" @click.self="ask = null">
      <form class="modal stack" role="dialog" aria-modal="true" aria-label="登录密码" @submit.prevent="submitAsk">
        <h3>登录 {{ ask.name }}</h3>
        <label class="field"><span>密码</span><input v-model="ask.password" class="text" type="password" required /></label>
        <p v-if="dialogError" class="error">{{ dialogError }}</p>
        <div class="head-actions">
          <button class="btn ghost" type="button" @click="ask = null">取消</button>
          <button class="btn primary">连接</button>
        </div>
      </form>
    </div>
  </div>
</template>

<script setup>
import { computed, nextTick, onActivated, onBeforeUnmount, onMounted, ref } from 'vue'
import Icon from '../components/Icon.vue'
import { api, download } from '../api'
import { bytes, isDemo } from '../format'
import { can } from '../session'

defineOptions({ name: 'Desktop' })

const sizes = [
  { id: '1280x720', label: '1280×720', width: 1280, height: 720 },
  { id: '1366x768', label: '1366×768', width: 1366, height: 768 },
  { id: '1600x900', label: '1600×900', width: 1600, height: 900 },
  { id: '1920x1080', label: '1920×1080', width: 1920, height: 1080 },
]
const scancodes = {
  Escape: [0x01], Digit1: [0x02], Digit2: [0x03], Digit3: [0x04], Digit4: [0x05], Digit5: [0x06], Digit6: [0x07], Digit7: [0x08], Digit8: [0x09], Digit9: [0x0A], Digit0: [0x0B],
  Minus: [0x0C], Equal: [0x0D], Backspace: [0x0E], Tab: [0x0F],
  KeyQ: [0x10], KeyW: [0x11], KeyE: [0x12], KeyR: [0x13], KeyT: [0x14], KeyY: [0x15], KeyU: [0x16], KeyI: [0x17], KeyO: [0x18], KeyP: [0x19],
  BracketLeft: [0x1A], BracketRight: [0x1B], Enter: [0x1C], ControlLeft: [0x1D],
  KeyA: [0x1E], KeyS: [0x1F], KeyD: [0x20], KeyF: [0x21], KeyG: [0x22], KeyH: [0x23], KeyJ: [0x24], KeyK: [0x25], KeyL: [0x26],
  Semicolon: [0x27], Quote: [0x28], Backquote: [0x29], ShiftLeft: [0x2A], Backslash: [0x2B],
  KeyZ: [0x2C], KeyX: [0x2D], KeyC: [0x2E], KeyV: [0x2F], KeyB: [0x30], KeyN: [0x31], KeyM: [0x32],
  Comma: [0x33], Period: [0x34], Slash: [0x35], ShiftRight: [0x36], NumpadMultiply: [0x37], AltLeft: [0x38], Space: [0x39], CapsLock: [0x3A],
  F1: [0x3B], F2: [0x3C], F3: [0x3D], F4: [0x3E], F5: [0x3F], F6: [0x40], F7: [0x41], F8: [0x42], F9: [0x43], F10: [0x44],
  NumLock: [0x45], ScrollLock: [0x46], Numpad7: [0x47], Numpad8: [0x48], Numpad9: [0x49], NumpadSubtract: [0x4A],
  Numpad4: [0x4B], Numpad5: [0x4C], Numpad6: [0x4D], NumpadAdd: [0x4E], Numpad1: [0x4F], Numpad2: [0x50], Numpad3: [0x51], Numpad0: [0x52], NumpadDecimal: [0x53],
  F11: [0x57], F12: [0x58],
  NumpadEnter: [0x1C, true], ControlRight: [0x1D, true], NumpadDivide: [0x35, true], AltRight: [0x38, true],
  Home: [0x47, true], ArrowUp: [0x48, true], PageUp: [0x49, true], ArrowLeft: [0x4B, true], ArrowRight: [0x4D, true],
  End: [0x4F, true], ArrowDown: [0x50, true], PageDown: [0x51, true], Insert: [0x52, true], Delete: [0x53, true],
  MetaLeft: [0x5B, true], MetaRight: [0x5C, true], ContextMenu: [0x5D, true],
}

const hosts = ref([])
const keyword = ref('')
const error = ref('')
const notice = ref('')
const dialogError = ref('')
const busy = ref(false)
const enabled = ref(true)
const tabs = ref([])
const activeId = ref(0)
const menuHost = ref(null)
const menuPos = ref({ top: 0, left: 0 })
const hostForm = ref(null)
const ask = ref(null)
const sideOpen = ref(localStorage.getItem('nwatch_desktop_side') !== '0')
const fullscreen = ref(false)
const pure = ref(false)
const dockOpen = ref(false)
let dockTimer = 0
let nativeFull = false
const selectedId = ref(0)
const hostFile = ref(null)
const sizeId = ref(localStorage.getItem('nwatch_desktop_size') || '1280x720')
const fileInput = ref(null)
const dirInput = ref(null)
const clipDialog = ref(null)
const maxUploadMB = ref(2048)
const sockets = new Map()
const held = new Set()
// 一段 4MB，小于普通接口 16MB 的请求体上限，进度也走得细一些。
const uploadChunk = 4 * 1024 * 1024
const clipTextMax = 1024 * 1024
let pasteWait = null
// 本机剪贴板里最后一次见到的文字。只有它变了，才说明本机又复制了新东西，需要送到远程。
let lastLocal = ''
let tabSeq = 0
let pingTimer = 0
let moveQueued = false
let pendingMove = null

const canWrite = computed(() => isDemo() || can('desktop.write'))
const canUse = computed(() => isDemo() || can('desktop.use'))
const filtered = computed(() => {
  const q = keyword.value.trim().toLowerCase()
  return hosts.value.filter((item) => !q || [item.name, item.host, item.username, item.domain].join(' ').toLowerCase().includes(q))
})
const active = computed(() => tabs.value.find((tab) => tab.id === activeId.value) || null)

onMounted(() => {
  window.addEventListener('keydown', onKeyDown)
  window.addEventListener('keyup', onKeyUp)
  window.addEventListener('mouseup', onWindowUp)
  window.addEventListener('blur', releaseHeld)
  window.addEventListener('click', closeMenus)
  window.addEventListener('resize', fitCanvases)
  window.visualViewport?.addEventListener('resize', fitCanvases)
  window.addEventListener('paste', onPaste)
  document.addEventListener('fullscreenchange', onNativeFull)
  load()
  pingTimer = window.setInterval(ping, 20000)
})
onActivated(() => active.value && focusCanvas(active.value))
onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeyDown)
  window.removeEventListener('keyup', onKeyUp)
  window.removeEventListener('mouseup', onWindowUp)
  window.removeEventListener('blur', releaseHeld)
  window.removeEventListener('click', closeMenus)
  window.removeEventListener('resize', fitCanvases)
  window.visualViewport?.removeEventListener('resize', fitCanvases)
  window.removeEventListener('paste', onPaste)
  document.removeEventListener('fullscreenchange', onNativeFull)
  window.clearTimeout(dockTimer)
  if (pure.value) exitPure()
  window.clearInterval(pingTimer)
  for (const tab of [...tabs.value]) closeTab(tab.id)
})

function currentSize() {
  return sizes.find((item) => item.id === sizeId.value) || sizes[0]
}
function saveSize() {
  localStorage.setItem('nwatch_desktop_size', sizeId.value)
}
function tabById(id) {
  return tabs.value.find((tab) => tab.id === Number(id)) || null
}
function hostTab(item) {
  return tabs.value.find((tab) => tab.hostId === item.id) || null
}
function focusHost(item) {
  const tab = hostTab(item)
  menuHost.value = null
  if (tab) activeId.value = tab.id
}
function who(tab) {
  const user = tab.domain ? `${tab.domain}\\${tab.username}` : tab.username
  const port = Number(tab.port) || 3389
  return port === 3389 ? `${user}@${tab.host}` : `${user}@${tab.host}:${port}`
}
function hostLine(item) {
  return who(item)
}
const badgePalette = ['#12b981', '#3b82f6', '#f59e0b', '#8b5cf6', '#14b8a6', '#f97316', '#6366f1', '#94a3b8']
function hostBadge(name) {
  const text = String(name || '').trim()
  const digits = text.match(/(\d{2,4})$/)
  if (digits) return digits[1]
  return text.slice(0, 1) || 'W'
}
function badgeColor(item) {
  const n = Math.abs(Number(item?.id) || 1)
  return badgePalette[(n - 1) % badgePalette.length]
}
function pickHost(item) {
  selectedId.value = item.id
  menuHost.value = null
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
  menuPos.value = { top: rect.bottom + 6, left: Math.max(8, rect.right - 148) }
  menuHost.value = item.id
}
function toggleSide() {
  sideOpen.value = !sideOpen.value
  localStorage.setItem('nwatch_desktop_side', sideOpen.value ? '1' : '0')
}
function toggleFull() {
  fullscreen.value = !fullscreen.value
  nextTick(fitCanvases)
}
// 纯全屏：画面铺满屏幕，工具栏收成顶部一条细线，鼠标移上去才展开。
function enterPure() {
  if (!active.value || active.value.status !== 'connected') return
  pure.value = true
  dockOpen.value = false
  const root = document.documentElement
  if (root.requestFullscreen && !document.fullscreenElement) {
    root.requestFullscreen().then(() => { nativeFull = true }).catch(() => { nativeFull = false })
  }
  nextTick(() => {
    fitCanvases()
    focusCanvas(active.value)
    requestAnimationFrame(fitCanvases)
  })
}
function exitPure() {
  if (!pure.value) return
  pure.value = false
  dockOpen.value = false
  window.clearTimeout(dockTimer)
  if (nativeFull && document.fullscreenElement) document.exitFullscreen?.().catch(() => {})
  nativeFull = false
  nextTick(() => {
    fitCanvases()
    focusCanvas(active.value)
    requestAnimationFrame(fitCanvases)
  })
}
function onNativeFull() {
  // 进入或离开浏览器全屏后，可视区域变了，画面要重新按新尺寸缩放。
  nextTick(fitCanvases)
  // 浏览器自己退出了全屏，页面也跟着退出纯全屏。
  if (pure.value && nativeFull && !document.fullscreenElement) {
    nativeFull = false
    exitPure()
  }
}
function showDock() {
  window.clearTimeout(dockTimer)
  dockOpen.value = true
}
function hideDock() {
  window.clearTimeout(dockTimer)
  dockTimer = window.setTimeout(() => { dockOpen.value = false }, 280)
}
function onStageMove(event) {
  if (!pure.value || dockOpen.value) return
  const stage = event.currentTarget.getBoundingClientRect()
  if (event.clientY - stage.top <= 8) showDock()
}
function activate(id) {
  activeId.value = id
  nextTick(() => {
    fitCanvas(tabById(id))
    focusCanvas(tabById(id))
  })
}
function focusCanvas(tab) {
  document.getElementById('desktop-' + tab?.id)?.focus()
}

async function load() {
  if (isDemo()) {
    hosts.value = [
      { id: 1, name: '办公机', host: '192.0.2.10', port: 3389, username: 'administrator', domain: '', hasPassword: true },
      { id: 2, name: '财务机', host: '192.0.2.20', port: 3389, username: 'ops', domain: 'CORP', hasPassword: true },
    ]
    return
  }
  error.value = ''
  try {
    const info = await api('/api/desktop')
    enabled.value = info.enabled !== false
    maxUploadMB.value = Number(info.maxUploadMB) || 2048
    hosts.value = (await api('/api/desktop/hosts')) || []
  } catch (err) {
    error.value = err.message
  }
}

function openHost(row) {
  dialogError.value = ''
  hostForm.value = row
    ? { id: row.id, name: row.name, host: row.host, port: row.port, username: row.username, domain: row.domain || '', password: '' }
    : { name: '', host: '', port: 3389, username: '', domain: '', password: '' }
}

async function saveHost() {
  const form = hostForm.value
  if (!form || isDemo()) {
    notice.value = isDemo() ? '演示模式不会保存主机' : ''
    hostForm.value = null
    return
  }
  dialogError.value = ''
  busy.value = true
  try {
    const body = { name: form.name, host: form.host, port: Number(form.port) || 3389, username: form.username, domain: form.domain, password: form.password }
    if (form.id) await api('/api/desktop/hosts/' + form.id, { method: 'PUT', body })
    else await api('/api/desktop/hosts', { method: 'POST', body })
    hostForm.value = null
    await load()
  } catch (err) {
    dialogError.value = err.message
  } finally {
    busy.value = false
  }
}

async function removeHost(item) {
  if (isDemo()) {
    hosts.value = hosts.value.filter((row) => row.id !== item.id)
    return
  }
  if (!window.confirm('删除主机「' + item.name + '」？已经打开的桌面会断开。')) return
  error.value = ''
  try {
    await api('/api/desktop/hosts/' + item.id, { method: 'DELETE' })
    for (const tab of tabs.value.filter((row) => row.hostId === item.id)) closeTab(tab.id)
    await load()
  } catch (err) {
    error.value = err.message
  }
}

async function exportHosts() {
  error.value = ''
  if (isDemo()) {
    notice.value = '演示模式不会导出密码。'
    return
  }
  try {
    await download('/api/desktop/hosts/export', 'nwatch-desktop-hosts.json')
  } catch (err) {
    error.value = err.message
  }
}

async function importHosts(event) {
  const file = event.target.files?.[0]
  event.target.value = ''
  if (!file || isDemo()) return
  error.value = ''
  notice.value = ''
  try {
    const parsed = JSON.parse(await file.text())
    const data = await api('/api/desktop/hosts/import', { method: 'POST', body: parsed })
    notice.value = `已导入：新建 ${data.created || 0} 台，更新 ${data.updated || 0} 台` + (data.notes?.length ? '。' + data.notes.join('；') : '')
    await load()
  } catch (err) {
    error.value = err.message
  }
}

async function connectHost(item, opts = {}) {
  menuHost.value = null
  selectedId.value = item.id
  if (!canUse.value || !enabled.value) return
  if (isDemo()) {
    notice.value = '演示模式不会连接远程桌面。'
    return
  }
  if (!item.hasPassword && !opts.password) {
    dialogError.value = ''
    ask.value = { id: item.id, name: item.name, password: '', newTab: !!opts.newTab }
    return
  }
  if (!opts.newTab) {
    const existing = tabs.value.find((tab) => tab.hostId === item.id && tab.status !== 'closed')
    if (existing) {
      activeId.value = existing.id
      nextTick(() => focusCanvas(existing))
      return
    }
  }
  const size = currentSize()
  const tab = {
    id: ++tabSeq,
    hostId: item.id,
    title: item.name,
    host: item.host,
    port: item.port,
    username: item.username,
    domain: item.domain || '',
    width: size.width,
    height: size.height,
    status: 'connecting',
    message: '正在连接…',
    sessionId: '',
    closing: false,
    resume: 0,
    clipboard: false,
    files: false,
    up: null,
    remote: null,
    note: '',
    clipText: '',
    synced: '',
    warned: false,
    manual: false,
    dropping: false,
    dragDepth: 0,
  }
  tabs.value.push(tab)
  const current = tabs.value[tabs.value.length - 1]
  activeId.value = current.id
  await nextTick()
  try {
    const data = await api('/api/desktop/sessions', {
      method: 'POST',
      body: { hostId: item.id, password: opts.password || '', width: size.width, height: size.height },
    })
    current.sessionId = data.sessionId
    current.width = data.width || size.width
    current.height = data.height || size.height
    openSocket(current, data.ticket)
  } catch (err) {
    current.status = 'closed'
    current.message = err.message
  }
}

function submitAsk() {
  const pending = ask.value
  const item = hosts.value.find((row) => row.id === pending?.id)
  ask.value = null
  if (item) connectHost(item, { password: pending.password, newTab: pending.newTab })
}

async function reconnect(tab) {
  menuHost.value = null
  if (!tab || isDemo()) return
  const item = hosts.value.find((row) => row.id === tab.hostId)
  tab.closing = true
  sockets.get(tab.id)?.close()
  if (tab.sessionId) await api('/api/desktop/sessions/' + tab.sessionId, { method: 'DELETE' }).catch(() => {})
  closeTab(tab.id)
  if (item) connectHost(item, { newTab: true, password: '' })
}

function closeTab(id) {
  const tab = tabById(id)
  if (!tab) return
  tab.closing = true
  sockets.get(id)?.close()
  sockets.delete(id)
  if (tab.sessionId && !isDemo()) api('/api/desktop/sessions/' + tab.sessionId, { method: 'DELETE' }).catch(() => {})
  tabs.value = tabs.value.filter((row) => row.id !== id)
  if (activeId.value === id) activeId.value = tabs.value.at(-1)?.id || 0
  if (pure.value && !tabs.value.length) exitPure()
}

function openSocket(tab, ticket) {
  const proto = location.protocol === 'https:' ? 'wss:' : 'ws:'
  const sock = new WebSocket(`${proto}//${location.host}/api/desktop/ws?ticket=${encodeURIComponent(ticket)}`)
  sock.binaryType = 'arraybuffer'
  sockets.set(tab.id, sock)
  sock.onmessage = (event) => onMessage(tab.id, event)
  sock.onclose = () => onSocketClose(tab.id)
}
function onMessage(id, event) {
  const tab = tabById(id)
  if (!tab) return
  if (typeof event.data === 'string') {
    let msg = {}
    try { msg = JSON.parse(event.data) } catch { return }
    if (msg.type === 'ready') {
      tab.width = msg.width || tab.width
      tab.height = msg.height || tab.height
      tab.status = 'connected'
      tab.message = ''
      tab.resume = 0
      tab.clipboard = !!msg.clipboard
      tab.files = !!msg.files
      const canvas = document.getElementById('desktop-' + tab.id)
      if (canvas) {
        canvas.width = tab.width
        canvas.height = tab.height
      }
      nextTick(() => {
        fitCanvas(tab)
        focusCanvas(tab)
      })
    }
    if (msg.type === 'clip') onRemoteText(tab, String(msg.text || ''))
    if (msg.type === 'files') {
      // 远程换了剪贴板内容，之前上传的文件已经不在上面了。
      if (tab.up?.state === 'ready') tab.up = null
      tab.remote = msg.count > 0 && Array.isArray(msg.items) && msg.items.length
        ? { seq: msg.seq, count: msg.count, size: msg.size || 0, items: msg.items, more: !!msg.more }
        : null
    }
    if (msg.type === 'resize' && msg.width > 0 && msg.height > 0) {
      tab.width = msg.width
      tab.height = msg.height
      const canvas = document.getElementById('desktop-' + tab.id)
      if (canvas) {
        canvas.width = tab.width
        canvas.height = tab.height
      }
      nextTick(() => fitCanvas(tab))
    }
    if (msg.type === 'notice') tab.note = String(msg.message || '')
    if (msg.type === 'close') {
      tab.closing = true
      tab.status = 'closed'
      tab.message = msg.message || '远程桌面已断开'
    }
    return
  }
  draw(tab, event.data)
}
async function onSocketClose(id) {
  const tab = tabById(id)
  if (!tab || tab.closing || tab.status === 'closed') return
  if (tab.resume > 0) {
    tab.status = 'closed'
    tab.message = tab.message || '远程桌面已断开'
    return
  }
  tab.resume += 1
  try {
    const data = await api('/api/desktop/sessions/' + tab.sessionId + '/ticket', { method: 'POST', body: {} })
    openSocket(tab, data.ticket)
  } catch (err) {
    tab.status = 'closed'
    tab.message = err.message || '远程桌面已断开'
  }
}
function draw(tab, buffer) {
  const canvas = document.getElementById('desktop-' + tab.id)
  if (!canvas) return
  if (canvas.width !== tab.width || canvas.height !== tab.height) {
    canvas.width = tab.width
    canvas.height = tab.height
  }
  const view = new DataView(buffer)
  const x = view.getUint16(0, true)
  const y = view.getUint16(2, true)
  const w = view.getUint16(4, true)
  const h = view.getUint16(6, true)
  if (!w || !h || buffer.byteLength < 8 + w * h * 4) return
  const pixels = new Uint8ClampedArray(buffer.slice(8, 8 + w * h * 4))
  canvas.getContext('2d').putImageData(new ImageData(pixels, w, h), x, y)
}
function fitCanvases() {
  for (const tab of tabs.value) fitCanvas(tab)
}
function fitCanvas(tab) {
  const canvas = document.getElementById('desktop-' + tab?.id)
  if (!canvas || !tab?.width || !tab?.height) return
  const view = canvas.parentElement
  if (!view) return
  // 只按当前看得见的区域缩放。画面容器如果伸到窗口外面，任务栏和标题栏会被裁掉。
  const rect = view.getBoundingClientRect()
  const visibleTop = Math.max(rect.top, 0)
  const visibleBottom = Math.min(rect.bottom, window.innerHeight)
  const visibleLeft = Math.max(rect.left, 0)
  const visibleRight = Math.min(rect.right, window.innerWidth)
  const availW = Math.max(1, Math.floor(visibleRight - visibleLeft))
  const availH = Math.max(1, Math.floor(visibleBottom - visibleTop))
  const scale = Math.min(availW / tab.width, availH / tab.height)
  if (!Number.isFinite(scale) || scale <= 0) return
  const w = Math.max(1, Math.min(availW, Math.round(tab.width * scale)))
  const h = Math.max(1, Math.min(availH, Math.round(tab.height * scale)))
  canvas.style.width = w + 'px'
  canvas.style.height = h + 'px'
  canvas.style.marginLeft = Math.max(0, Math.floor(visibleLeft - rect.left + (availW - w) / 2)) + 'px'
  canvas.style.marginTop = Math.max(0, Math.floor(visibleTop - rect.top + (availH - h) / 2)) + 'px'
  view.scrollTop = 0
  view.scrollLeft = 0
  if (!canvas.dataset.fitted && typeof ResizeObserver !== 'undefined') {
    canvas.dataset.fitted = '1'
    const obs = new ResizeObserver(() => fitCanvas(tabById(canvas.dataset.tab)))
    obs.observe(view)
  }
}
function point(canvas, event) {
  const rect = canvas.getBoundingClientRect()
  const bw = canvas.width
  const bh = canvas.height
  if (!rect.width || !rect.height || !bw || !bh) return { x: 0, y: 0 }
  const x = Math.round((event.clientX - rect.left) * (bw / rect.width))
  const y = Math.round((event.clientY - rect.top) * (bh / rect.height))
  return {
    x: Math.max(0, Math.min(bw - 1, x)),
    y: Math.max(0, Math.min(bh - 1, y)),
  }
}
function send(tab, msg) {
  const sock = sockets.get(tab?.id)
  if (!sock || sock.readyState !== WebSocket.OPEN) return
  sock.send(JSON.stringify(msg))
}
function onDown(tab, event) {
  event.currentTarget.focus()
  event.preventDefault()
  const pos = point(event.currentTarget, event)
  tab.pointer = pos
  send(tab, { type: 'mouse', ...pos, button: event.button, down: true })
}
function onMove(tab, event) {
  tab.pointer = point(event.currentTarget, event)
  pendingMove = tab
  if (moveQueued) return
  moveQueued = true
  requestAnimationFrame(() => {
    moveQueued = false
    const current = pendingMove
    pendingMove = null
    if (!current?.pointer) return
    send(current, { type: 'move', ...current.pointer })
  })
}
function onUp(tab, event) {
  const pos = point(event.currentTarget, event)
  tab.pointer = pos
  send(tab, { type: 'mouse', ...pos, button: event.button, down: false })
}
function onWindowUp(event) {
  const tab = active.value
  if (!tab?.pointer || event.target?.dataset?.tab) return
  send(tab, { type: 'mouse', ...tab.pointer, button: event.button, down: false })
}
function onWheel(tab, event) {
  const pos = point(event.currentTarget, event)
  send(tab, { type: 'wheel', ...pos, delta: event.deltaY })
}
function onKeyDown(event) {
  if (event.repeat || held.has(event.code)) return
  const tab = keyTab()
  const spec = tab && scancodes[event.code]
  if (!spec) return
  if (event.code === 'KeyV' && (event.ctrlKey || event.metaKey) && !event.altKey && (tab.clipboard || tab.files)) {
    // 不拦这次按键，浏览器才会给出粘贴事件。V 等本机内容送到远程之后再补发。
    holdPaste(tab, event.metaKey && !event.ctrlKey)
    return
  }
  event.preventDefault()
  held.add(event.code)
  send(tab, { type: 'key', code: spec[0], extended: !!spec[1], down: true })
}
function onKeyUp(event) {
  const spec = scancodes[event.code]
  const tab = keyTab()
  const wasHeld = held.delete(event.code)
  if (!spec || !tab) return
  if (event.code === 'KeyV' && !wasHeld) return
  event.preventDefault()
  send(tab, { type: 'key', code: spec[0], extended: !!spec[1], down: false })
}
function keyTab() {
  const el = document.activeElement
  if (!el || el.tagName !== 'CANVAS' || !el.dataset.tab) return null
  const tab = tabById(el.dataset.tab)
  return tab?.status === 'connected' ? tab : null
}
function releaseHeld() {
  const tab = active.value
  for (const code of held) {
    const spec = scancodes[code]
    if (spec && tab) send(tab, { type: 'key', code: spec[0], extended: !!spec[1], down: false })
  }
  held.clear()
}
function sendCAD(tab) {
  send(tab, { type: 'cad' })
  focusCanvas(tab)
}
function ping() {
  for (const tab of tabs.value) {
    if (tab.status === 'connected') send(tab, { type: 'ping' })
  }
}

function tapKey(tab, code, extended = false) {
  send(tab, { type: 'key', code, extended, down: true })
  send(tab, { type: 'key', code, extended, down: false })
}
function holdPaste(tab, meta) {
  if (pasteWait) window.clearTimeout(pasteWait.timer)
  // 剪贴板是空的时候有的浏览器不给粘贴事件，等一下还没来就直接把按键发过去。
  pasteWait = { tab, meta, timer: window.setTimeout(() => finishPaste(), 400) }
}
function finishPaste() {
  const wait = pasteWait
  pasteWait = null
  if (!wait) return
  window.clearTimeout(wait.timer)
  const tab = wait.tab
  if (!wait.meta) {
    tapKey(tab, 0x2F)
    return
  }
  // Mac 上按的是 Command+V。远程那边先放开 Win 键，再按一次 Ctrl+V。
  for (const code of ['MetaLeft', 'MetaRight']) {
    if (!held.delete(code)) continue
    send(tab, { type: 'key', code: scancodes[code][0], extended: true, down: false })
  }
  send(tab, { type: 'key', code: 0x1D, extended: false, down: true })
  tapKey(tab, 0x2F)
  send(tab, { type: 'key', code: 0x1D, extended: false, down: false })
}
function onPaste(event) {
  const tab = keyTab()
  if (!tab) return
  event.preventDefault()
  const files = [...(event.clipboardData?.files || [])]
  const text = event.clipboardData?.getData('text/plain') || ''
  if (files.length && tab.files) {
    const sig = files.map((file) => `${file.name}:${file.size}:${file.lastModified}`).join('|')
    if (tab.up?.state === 'ready' && tab.up.sig === sig) {
      // 这几个文件刚传过，已经在远程剪贴板上，这次直接粘贴。
      if (pasteWait) finishPaste()
      return
    }
    // 文件要先传完才能粘贴，这次不补发 V。传完后页面会提示再按一次 Ctrl+V。
    if (pasteWait) window.clearTimeout(pasteWait.timer)
    pasteWait = null
    uploadEntries(tab, files.map((file) => ({ file, rel: file.name })), [], sig)
    return
  }
  if (tab.clipboard) offerLocal(tab, text)
  if (pasteWait) finishPaste()
}
// 本机剪贴板里的文字和上次见到的不一样，才送到远程。这样远程自己复制的内容、
// 或者刚在「剪贴板」里手动送过去的内容，不会被本机的旧内容顶掉。
function offerLocal(tab, text) {
  if (tab.manual) {
    tab.manual = false
    lastLocal = text
    return
  }
  if (!text || text === lastLocal) return
  lastLocal = text
  pushText(tab, text)
}
function pushText(tab, text) {
  if (!text || text === tab.synced) return true
  if (new Blob([text]).size > clipTextMax) {
    tab.note = '这段文字超过 1MB，没有送到远程电脑。'
    return false
  }
  tab.synced = text
  send(tab, { type: 'clip', text })
  return true
}
// 画面拿到焦点时，如果浏览器已经允许读剪贴板，就把本机复制的文字先送过去。不会主动弹出授权。
async function pullLocal(tab) {
  if (!tab?.clipboard || tab.status !== 'connected' || !navigator.clipboard?.readText || !navigator.permissions?.query) return
  try {
    const state = await navigator.permissions.query({ name: 'clipboard-read' })
    if (state.state !== 'granted') return
    offerLocal(tab, await navigator.clipboard.readText())
  } catch { /* 浏览器不支持或者没有授权时什么都不做 */ }
}
async function onRemoteText(tab, text) {
  tab.clipText = text
  tab.synced = text
  if (clipDialog.value?.tabId === tab.id) clipDialog.value.text = text
  if (!text || tab.id !== activeId.value) return
  if (await writeLocal(text, tab)) {
    lastLocal = text
    return
  }
  if (!tab.warned) {
    tab.warned = true
    tab.note = '远程电脑复制了文字，但浏览器不允许自动写到本机剪贴板。点「剪贴板」可以看到并复制。'
  }
}
async function writeLocal(text, tab) {
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text)
      return true
    }
  } catch { /* 换老办法再试一次 */ }
  const area = document.createElement('textarea')
  area.value = text
  area.setAttribute('readonly', '')
  area.style.cssText = 'position:fixed;left:-9999px;top:0;opacity:0'
  document.body.appendChild(area)
  area.select()
  let ok = false
  try { ok = document.execCommand('copy') } catch { ok = false }
  area.remove()
  if (tab && !clipDialog.value) focusCanvas(tab)
  return ok
}
function openClip(tab) {
  dialogError.value = ''
  clipDialog.value = { tabId: tab.id, text: tab.clipText || '' }
}
function closeClip() {
  const tab = tabById(clipDialog.value?.tabId)
  clipDialog.value = null
  if (tab) nextTick(() => focusCanvas(tab))
}
function sendClipText() {
  const dialog = clipDialog.value
  const tab = tabById(dialog?.tabId)
  if (!tab || !dialog.text) return
  dialogError.value = ''
  if (new Blob([dialog.text]).size > clipTextMax) {
    dialogError.value = '文字不能超过 1MB'
    return
  }
  tab.synced = dialog.text
  tab.manual = true
  send(tab, { type: 'clip', text: dialog.text })
  closeClip()
}
async function copyClipLocal() {
  const dialog = clipDialog.value
  if (!dialog?.text) return
  if (await writeLocal(dialog.text, null)) {
    lastLocal = dialog.text
    dialogError.value = ''
    return
  }
  dialogError.value = '浏览器不允许写剪贴板，请选中文字后按 Ctrl+C'
}

function upPercent(up) {
  if (!up?.size) return up?.total ? Math.round((up.done / up.total) * 100) + '%' : '0%'
  return Math.min(100, Math.round((up.sent / up.size) * 100)) + '%'
}
function pickFiles(folder) {
  const input = folder ? dirInput.value : fileInput.value
  input?.click()
}
function onPick(folder, event) {
  const picked = [...(event.target.files || [])]
  event.target.value = ''
  const tab = active.value
  if (!tab || !picked.length) return
  uploadEntries(tab, picked.map((file) => ({ file, rel: folder ? (file.webkitRelativePath || file.name) : file.name })))
}
function uploadURL(tab, batch, rel, offset) {
  return `/api/desktop/sessions/${tab.sessionId}/uploads/${batch}?path=${encodeURIComponent(rel)}&offset=${offset}`
}
async function uploadEntries(tab, list, dirs = [], sig = '') {
  if (!tab?.files || tab.status !== 'connected' || (!list.length && !dirs.length)) return
  if (tab.up?.state === 'sending') {
    tab.note = '上一批文件还在上传，传完再试。'
    return
  }
  tab.note = ''
  tab.up = { state: 'sending', done: 0, total: list.length, sent: 0, size: list.reduce((sum, item) => sum + item.file.size, 0), label: list[0]?.rel || dirs[0] || '', batch: '', cancelled: false }
  const up = tab.up
  try {
    const tooBig = list.find((item) => item.file.size > maxUploadMB.value * 1024 * 1024)
    if (tooBig) throw new Error(`「${tooBig.rel}」超过 ${maxUploadMB.value}MB，不能上传`)
    const begin = await api(`/api/desktop/sessions/${tab.sessionId}/uploads`, { method: 'POST', body: {} })
    up.batch = begin.batch
    for (const dir of dirs) {
      if (up.cancelled) throw new Error('已取消')
      await api(uploadURL(tab, up.batch, dir, 0) + '&dir=1', { method: 'PUT', body: new Blob([]) })
    }
    for (const item of list) {
      up.label = item.rel
      let offset = 0
      do {
        if (up.cancelled) throw new Error('已取消')
        const part = item.file.slice(offset, offset + uploadChunk)
        await api(uploadURL(tab, up.batch, item.rel, offset), { method: 'PUT', body: part })
        offset += part.size
        up.sent += part.size
      } while (offset < item.file.size)
      up.done += 1
    }
    const result = await api(`/api/desktop/sessions/${tab.sessionId}/uploads/${up.batch}/commit`, { method: 'POST', body: {} })
    tab.up = { state: 'ready', files: result.files || 0, size: result.size || 0, sig }
  } catch (err) {
    if (up.batch) api(`/api/desktop/sessions/${tab.sessionId}/uploads/${up.batch}`, { method: 'DELETE' }).catch(() => {})
    tab.up = up.cancelled ? null : { state: 'failed', message: err.message || '请求失败' }
  }
  if (tab.id === activeId.value && !clipDialog.value) focusCanvas(tab)
}
function cancelUpload(tab) {
  if (tab.up?.state === 'sending') tab.up.cancelled = true
}
async function downloadRemote(tab, index) {
  tab.note = ''
  try {
    const data = await api(`/api/desktop/sessions/${tab.sessionId}/download`, { method: 'POST', body: index >= 0 ? { index } : {} })
    const link = document.createElement('a')
    link.href = '/api/desktop/download?ticket=' + encodeURIComponent(data.ticket)
    link.download = ''
    document.body.appendChild(link)
    link.click()
    link.remove()
  } catch (err) {
    tab.note = err.message || '下载失败'
  }
  focusCanvas(tab)
}
function hasFiles(event) {
  return [...(event.dataTransfer?.types || [])].includes('Files')
}
function onDragEnter(tab, event) {
  if (!tab.files || tab.status !== 'connected' || !hasFiles(event)) return
  tab.dragDepth += 1
  tab.dropping = true
}
function onDragOver(tab, event) {
  if (!tab.files || tab.status !== 'connected' || !hasFiles(event)) return
  event.preventDefault()
  tab.dropping = true
}
function onDragLeave(tab) {
  tab.dragDepth = Math.max(0, tab.dragDepth - 1)
  if (tab.dragDepth === 0) tab.dropping = false
}
async function onDrop(tab, event) {
  if (!tab.files || tab.status !== 'connected' || !hasFiles(event)) return
  event.preventDefault()
  tab.dropping = false
  tab.dragDepth = 0
  const out = []
  const dirs = []
  const entries = [...event.dataTransfer.items].map((item) => item.webkitGetAsEntry?.()).filter(Boolean)
  try {
    if (entries.length) {
      for (const entry of entries) await filesFromEntry(entry, '', out, dirs)
    } else {
      for (const file of event.dataTransfer.files) out.push({ file, rel: file.name })
    }
  } catch (err) {
    tab.note = '读不到拖进来的文件：' + (err.message || '浏览器拒绝了')
    return
  }
  await uploadEntries(tab, out, dirs)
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
// 空文件夹不带任何文件，单独记下来，上传时照样建出来。
async function filesFromEntry(entry, prefix, out, dirs) {
  if (entry.isFile) {
    const file = await new Promise((resolve, reject) => entry.file(resolve, reject))
    out.push({ file, rel: prefix ? `${prefix}/${file.name}` : file.name })
    return
  }
  if (!entry.isDirectory) return
  const children = await readEntries(entry.createReader())
  const next = prefix ? `${prefix}/${entry.name}` : entry.name
  if (!children.length) dirs.push(next)
  for (const child of children) await filesFromEntry(child, next, out, dirs)
}
</script>
