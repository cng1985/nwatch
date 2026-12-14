<template>
  <div>
    <div class="page-head">
      <div>
        <h1>登录日志</h1>
        <p>记录每次登录成功和失败。密码不会写入日志。</p>
      </div>
      <button class="btn ghost" @click="load">刷新</button>
    </div>
    <div class="toolbar">
      <select v-model="result" class="select" @change="page = 1; load()">
        <option value="">全部结果</option>
        <option value="success">成功</option>
        <option value="fail">失败</option>
      </select>
      <input v-model="keyword" class="search" placeholder="搜索用户名或 IP" @keyup.enter="page = 1; load()" />
      <button class="btn ghost" @click="page = 1; load()">查询</button>
    </div>
    <p v-if="error" class="error">{{ error }}</p>
    <div class="card table-wrap">
      <table>
        <thead><tr><th style="width:180px">时间</th><th>用户</th><th>IP</th><th style="width:80px">结果</th><th>说明</th></tr></thead>
        <tbody>
          <tr v-for="row in items" :key="row.id">
            <td>{{ clock(row.createdAt) }}</td>
            <td>{{ row.username || '-' }}</td>
            <td>{{ row.ip || '-' }}<small v-if="row.userAgent" style="display:block;color:#7e8c98">{{ row.userAgent }}</small></td>
            <td><span class="status" :class="row.success ? 'UP' : 'DOWN'">{{ row.success ? '成功' : '失败' }}</span></td>
            <td>{{ row.message }}</td>
          </tr>
          <tr v-if="!items.length"><td colspan="5" class="empty">这个条件下没有登录日志</td></tr>
        </tbody>
      </table>
      <div class="pager">
        <button class="btn ghost" :disabled="page === 1" @click="page--; load()">上一页</button>
        <span class="demo-note">{{ total }} 条</span>
        <button class="btn ghost" :disabled="page * 20 >= total" @click="page++; load()">下一页</button>
      </div>
    </div>
  </div>
</template>

<script setup>
import { onMounted, ref } from 'vue'
import { api } from '../api'
import { clock, isDemo } from '../format'

const items = ref([])
const total = ref(0)
const page = ref(1)
const result = ref('')
const keyword = ref('')
const error = ref('')

async function load() {
  error.value = ''
  if (isDemo()) {
    items.value = [
      { id: 1, username: 'admin', ip: '127.0.0.1', userAgent: '演示浏览器', success: true, message: '登录成功', createdAt: new Date().toISOString() },
      { id: 2, username: 'admin', ip: '127.0.0.1', userAgent: '', success: false, message: '用户名或密码错误', createdAt: new Date(Date.now() - 60000).toISOString() },
    ]
    total.value = items.value.length
    return
  }
  try {
    const params = new URLSearchParams({ page: String(page.value), pageSize: '20' })
    if (result.value) params.set('result', result.value)
    if (keyword.value.trim()) params.set('keyword', keyword.value.trim())
    const data = await api('/api/access/login-logs?' + params.toString())
    items.value = data.items || []
    total.value = data.total || 0
  } catch (err) {
    error.value = err.message || '查询登录日志失败'
  }
}

onMounted(load)
</script>
