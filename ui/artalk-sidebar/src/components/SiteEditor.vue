<script setup lang="ts">
import type { ArtalkType } from 'artalk'
import { artalk } from '../global'

const props = defineProps<{
  site: ArtalkType.SiteData
}>()

const emit = defineEmits<{
  (evt: 'close'): void
  (evt: 'update', page: ArtalkType.SiteData): void
  (evt: 'remove', id: number): void
}>()

const { site } = toRefs(props)
const isLoading = ref(false)
const editFieldKey = ref<keyof ArtalkType.SiteData | null>(null)
const quietEnabled = ref(
  Boolean(
    site.value.quiet_hours_enabled ??
    site.value.do_not_disturb ??
    site.value.do_not_disturb_enabled,
  ),
)
const quietStart = ref(site.value.quiet_hours_start || site.value.quiet_start || '23:00')
const quietEnd = ref(site.value.quiet_hours_end || site.value.quiet_end || '08:00')
const quietSaving = ref(false)
const quietError = ref('')
const editFieldVal = computed(() => {
  if (editFieldKey.value === 'urls') return site.value.urls_raw || ''
  return String(editFieldKey.value ? site.value[editFieldKey.value!] || '' : '')
})

const { t } = useI18n()

function close() {
  emit('close')
}

function openURL(url: string) {
  window.open(url)
}

function rename() {
  editFieldKey.value = 'name'
}

function editURL() {
  editFieldKey.value = 'urls'
}

function del() {
  const del = async () => {
    isLoading.value = true
    try {
      await artalk!.ctx.getApi().sites.deleteSite(site.value.id)
    } catch (err: any) {
      alert(err.message)
      console.error(err)
      return
    } finally {
      isLoading.value = false
    }
    emit('remove', site.value.id)
  }
  if (window.confirm(t('siteDeleteConfirm', { name: site.value.name }))) del()
}

async function onFieldEditorYes(val: string) {
  if (!editFieldKey.value) return

  if (editFieldVal.value !== val) {
    isLoading.value = true
    let s: ArtalkType.SiteData
    try {
      let finalVal: string | string[] = val
      if (Array.isArray(site.value[editFieldKey.value]))
        finalVal = val
          .split(',')
          .map((v) => v.trim())
          .filter((v) => !!v)
      s = (
        await artalk!.ctx.getApi().sites.updateSite(site.value.id, {
          ...site.value,
          [editFieldKey.value]: finalVal,
        })
      ).data
    } catch (err: any) {
      alert(err.message)
      console.error(err)
      return false
    } finally {
      isLoading.value = false
    }
    emit('update', s)
  }

  editFieldKey.value = null
  return true
}

function onFiledEditorNo() {
  editFieldKey.value = null
}

const clockPattern = /^([01]\d|2[0-3]):[0-5]\d$/

async function saveQuietHours() {
  quietError.value = ''
  if (!clockPattern.test(quietStart.value) || !clockPattern.test(quietEnd.value)) {
    quietError.value = t('quietHoursInvalidTime')
    return
  }

  quietSaving.value = true
  try {
    const updated = (
      await artalk!.ctx.getApi().sites.updateSite(site.value.id, {
        name: site.value.name,
        urls: site.value.urls,
        quiet_hours_enabled: quietEnabled.value,
        quiet_hours_start: quietStart.value,
        quiet_hours_end: quietEnd.value,
      })
    ).data
    emit('update', updated as ArtalkType.SiteData)
  } catch (err: any) {
    quietError.value = err?.message || t('opFailed')
  } finally {
    quietSaving.value = false
  }
}
</script>

<template>
  <div class="atk-site-edit">
    <div class="atk-header">
      <div class="atk-site-info">
        <span class="atk-site-name" @click="!site.first_url || openURL(site.first_url)">
          {{ site.name }}
        </span>
        <span class="atk-site-urls">
          <div v-for="(url, i) in site.urls" :key="i" class="atk-url-item" @click="openURL(url)">
            {{ url }}
          </div>
        </span>
      </div>
      <div class="atk-close-btn" @click="close()">
        <i class="atk-icon atk-icon-close"></i>
      </div>
    </div>
    <div class="atk-main">
      <div class="atk-quiet-hours">
        <div class="atk-quiet-head">
          <label class="atk-quiet-switch">
            <input
              v-model="quietEnabled"
              type="checkbox"
              :disabled="quietSaving"
              @change="saveQuietHours"
            />
            <span>{{ t('quietHours') }}</span>
          </label>
          <span class="atk-quiet-hint">{{ t('quietHoursHint') }}</span>
        </div>
        <div v-if="quietEnabled" class="atk-quiet-times">
          <input
            v-model="quietStart"
            type="time"
            :disabled="quietSaving"
            aria-label="quiet start"
            @change="saveQuietHours"
          />
          <span class="atk-quiet-dash">–</span>
          <input
            v-model="quietEnd"
            type="time"
            :disabled="quietSaving"
            aria-label="quiet end"
            @change="saveQuietHours"
          />
          <button
            type="button"
            class="atk-btn atk-quiet-save"
            :disabled="quietSaving"
            @click="saveQuietHours"
          >
            {{ quietSaving ? t('quietHoursSaving') : t('save') }}
          </button>
        </div>
        <div v-if="quietError" class="atk-quiet-error">{{ quietError }}</div>
      </div>
      <div class="atk-site-text-actions">
        <div class="atk-item atk-rename-btn" @click="rename()">
          {{ t('rename') }}
        </div>
        <div class="atk-item atk-edit-url-btn" @click="editURL()">{{ t('edit') }} URL</div>
        <!--<div class="atk-item atk-export-btn">Export</div>
        <div class="atk-item atk-import-btn">Import</div>-->
      </div>
      <div class="atk-site-btn-actions">
        <div class="atk-item atk-del-btn" @click="del()">
          <i class="atk-icon atk-icon-del"></i>
        </div>
      </div>
      <LoadingLayer v-if="isLoading" style="z-index: 1000" />
      <ItemTextEditor
        v-if="!!editFieldKey"
        :init-value="editFieldVal"
        @yes="onFieldEditorYes"
        @no="onFiledEditorNo"
      />
    </div>
  </div>
</template>

<style scoped lang="scss">
.atk-quiet-hours {
  margin: 0 30px 16px;
  padding: 14px 16px;
  border: 1px solid var(--at-color-border, #e4e7eb);
  border-radius: 6px;
  background: var(--at-color-bg-grey, #f7f8fa);

  .atk-quiet-head {
    display: flex;
    align-items: center;
    gap: 12px;
    flex-wrap: wrap;
  }

  .atk-quiet-switch {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    font-weight: 600;
    cursor: pointer;
  }

  .atk-quiet-hint {
    color: var(--at-color-sub, #7b8794);
    font-size: 12px;
  }

  .atk-quiet-times {
    display: flex;
    align-items: center;
    gap: 8px;
    margin-top: 12px;
    flex-wrap: wrap;

    input[type='time'] {
      height: 32px;
      padding: 0 8px;
      border: 1px solid var(--at-color-border, #d9e2ec);
      border-radius: 4px;
      background: var(--at-color-bg, #fff);
      color: var(--at-color-text, #1f2933);
    }

    .atk-quiet-dash {
      color: var(--at-color-sub, #7b8794);
    }

    .atk-quiet-save {
      height: 32px;
      padding: 0 14px;
      border: none;
      border-radius: 4px;
      background: var(--at-color-primary, #0083ff);
      color: #fff;
      cursor: pointer;

      &:disabled {
        opacity: 0.6;
        cursor: wait;
      }
    }
  }

  .atk-quiet-error {
    margin-top: 8px;
    color: #d64545;
    font-size: 12px;
  }
}
</style>
