<template>
  <div class="exp-tree">
    <div v-for="item in items" :key="item.path || item.name">
      <div class="exp-tree-row" :class="{ on: item.path === current }" :style="{ paddingLeft: (6 + depth * 14) + 'px' }">
        <button type="button" class="exp-twist" :aria-label="expanded[item.path] ? '折叠' : '展开'" @click.stop="$emit('toggle', item)">{{ expanded[item.path] ? '▾' : '▸' }}</button>
        <button type="button" class="exp-tree-name" @click="$emit('open', item.path)">
          <i class="exp-glyph" :class="item.kind === 'drive' ? 'drive' : 'folder'"></i>
          <span>{{ item.name }}</span>
        </button>
      </div>
      <FolderBranch
        v-if="expanded[item.path]"
        :items="kids[item.path] || []"
        :current="current"
        :depth="depth + 1"
        :expanded="expanded"
        :kids="kids"
        @open="$emit('open', $event)"
        @toggle="$emit('toggle', $event)"
      />
    </div>
  </div>
</template>

<script setup>
defineOptions({ name: 'FolderBranch' })
defineProps({
  items: { type: Array, default: () => [] },
  current: { type: String, default: '' },
  depth: { type: Number, default: 0 },
  expanded: { type: Object, default: () => ({}) },
  kids: { type: Object, default: () => ({}) },
})
defineEmits(['open', 'toggle'])
</script>
