<script setup lang="ts">
import { ListChecks, Plus, Search, Trash2 } from '@lucide/vue'
import { computed, nextTick, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { ModelCandidate } from '@modern/api/model-discovery'
import {
  AppButton,
  AppCollectionState,
  AppIconButton,
  AppListFrame,
  AppPagination,
  AppSwitch,
  AppTagInput,
  AppTextField,
} from '@modern/components/ui'
import { useURLState, positivePage } from '@modern/app/url-state'
import { useLoadingActivity, useLoadingFeedback } from '@modern/components/ui/loading'
import { hasClaudeAdapter, visibleAliases } from '@shared/models/model-aliases'
import ModelSelectionDialog from '../models/ModelSelectionDialog.vue'
import ModelSourceBadges from '../models/ModelSourceBadges.vue'
import ModelPriceBadge from '../models/ModelPriceBadge.vue'
import {
  newModel,
  modelErrors,
  modelRoutes,
  setAliases,
  setClaudeAdapter,
  sortModelsForDisplay,
  type GroupDraftModel,
  type ModelColumn,
  type ModelDraftError,
} from './group-create-rules'

const props = defineProps<{
  layout?: 'form' | 'list'
  candidates: readonly ModelCandidate[]
  connectionRevision: number
  discoverySupported: boolean
  canDiscover: boolean
  loading: boolean
  discoveryError?: string
  disabled?: boolean
  attempted?: boolean
  configuredPricing?: ReadonlyMap<string, Pick<ModelCandidate, 'pricingStatus' | 'pricingSource'>>
}>()
const models = defineModel<GroupDraftModel[]>({ required: true })
const emit = defineEmits<{ discover: []; cancelDiscovery: [] }>()
const { t, n } = useI18n()
const view = useURLState(
  ['models_q', 'models_page', 'models_size', 'pick_models'],
  (query) => ({
    q: typeof query.models_q === 'string' ? query.models_q : '',
    page: positivePage(query.models_page),
    size: [10, 20, 50].includes(Number(query.models_size)) ? Number(query.models_size) : 10,
    choosing: query.pick_models === '1',
  }),
  (value) => ({
    ...(value.q ? { models_q: value.q } : {}),
    ...(value.page > 1 ? { models_page: String(value.page) } : {}),
    ...(value.size !== 10 ? { models_size: String(value.size) } : {}),
    ...(value.choosing ? { pick_models: '1' } : {}),
  }),
)
const choosing = computed({
  get: () => view.value.choosing,
  set: (value) => {
    view.value.choosing = value
  },
})
const loaded = ref(false)
const search = computed({
  get: () => view.value.q,
  set: (value) => {
    view.value.q = value
    view.value.page = 1
  },
})
const page = computed({
  get: () => view.value.page,
  set: (value) => {
    view.value.page = value
  },
})
const pageSize = computed({
  get: () => view.value.size,
  set: (value) => {
    view.value.size = value
    view.value.page = 1
  },
})
const list = ref<InstanceType<typeof AppListFrame>>()
const instanceId = useId()
// 每行三列可聚焦控件：ID 输入、别名 tag 输入、Claude 适配开关。AppTextField/AppTagInput
// 暴露 focus()；AppSwitch 不暴露，只能落在组件根元素上（经 reka-ui 的 useForwardExpose
// 转发为内层 button 的 $el），因此聚焦时先试 focus() 再退回 $el.focus()。
type FocusableField = { focus?(): void; $el?: HTMLElement }
const fields = new Map<number, Partial<Record<ModelColumn, FocusableField>>>()
const filtering = ref(false)
const feedback = useLoadingFeedback(filtering)
let trigger: HTMLElement | undefined
let nextKey = 1
// 固定每行进入表单时的排序锚点，避免编辑模型 ID 或新建空行时位置跳动失焦。
const sortAnchors = new Map<number, string>()
function syncSortAnchors(items: readonly GroupDraftModel[]): void {
  const active = new Set(items.map((item) => item.key))
  for (const key of sortAnchors.keys()) {
    if (!active.has(key)) sortAnchors.delete(key)
  }
  for (const item of items) {
    if (!sortAnchors.has(item.key)) sortAnchors.set(item.key, item.id.trim())
  }
}
watch(models, syncSortAnchors, { immediate: true, flush: 'sync' })
const routes = computed(() => modelRoutes(models.value))
const errors = computed(() => modelErrors(models.value))
const candidatesByID = computed(
  () => new Map(props.candidates.map((candidate) => [candidate.id, candidate])),
)
const orderedModels = computed(() => {
  void props.connectionRevision
  return sortModelsForDisplay(models.value, sortAnchors)
})
const filtered = computed(() => {
  const terms = search.value.trim().toLocaleLowerCase().split(/\s+/u).filter(Boolean)
  return orderedModels.value.filter((model) =>
    terms.every((term) =>
      [model.id, visibleAliases(model.aliases).join(' ')]
        .join(' ')
        .toLocaleLowerCase()
        .includes(term),
    ),
  )
})
function columnErrorText(model: GroupDraftModel, column: ModelColumn): string {
  if (!props.attempted) return ''
  const error: ModelDraftError | undefined = errors.value.get(model.key)
  if (error?.column !== column) return ''
  if (column === 'claude') return t('groupCreate.claudeAdapterConflict')
  if (column === 'id' && !error.name) return t('groupCreate.modelIDRequired')
  return t('groupCreate.modelConflict', { name: error.name })
}
const rows = computed(() =>
  filtered.value
    .slice((page.value - 1) * pageSize.value, page.value * pageSize.value)
    .map((model) => ({
      model,
      errors: {
        id: columnErrorText(model, 'id'),
        alias: columnErrorText(model, 'alias'),
        claude: columnErrorText(model, 'claude'),
      },
    })),
)

watch([search, page, pageSize], async () => {
  filtering.value = true
  list.value?.scrollToTop()
  await nextTick()
  filtering.value = false
})
watch(
  () => filtered.value.length,
  (length) => {
    page.value = Math.min(page.value, Math.max(1, Math.ceil(length / pageSize.value)))
  },
)
watch(
  () => props.loading,
  (loading, previous) => {
    if (choosing.value && previous && !loading && !props.discoveryError) loaded.value = true
  },
)
watch(
  () => props.connectionRevision,
  () => {
    loaded.value = false
    choosing.value = false
    sortAnchors.clear()
    syncSortAnchors(models.value)
  },
)
watch(
  [choosing, () => props.canDiscover],
  ([open, allowed]) => {
    if (open && allowed && !loaded.value && !props.loading) emit('discover')
  },
  { immediate: true },
)
function fieldRef(key: number, column: ModelColumn, element: unknown): void {
  const entry = fields.get(key) ?? {}
  if (element && typeof element === 'object' && ('focus' in element || '$el' in element))
    entry[column] = element as FocusableField
  else delete entry[column]
  if (Object.keys(entry).length) fields.set(key, entry)
  else fields.delete(key)
}
function reserveKeys(): void {
  for (const model of models.value) nextKey = Math.max(nextKey, model.key + 1)
}
async function focusModel(model: GroupDraftModel, column: ModelColumn = 'id'): Promise<void> {
  search.value = ''
  await nextTick()
  const index = orderedModels.value.findIndex((item) => item.key === model.key)
  if (index >= 0) page.value = Math.floor(index / pageSize.value) + 1
  await nextTick()
  const field = fields.get(model.key)?.[column]
  if (typeof field?.focus === 'function') field.focus()
  else field?.$el?.focus()
  field?.$el?.scrollIntoView({ block: 'nearest' })
}
async function addManual(): Promise<void> {
  if (props.disabled) return
  reserveKeys()
  const model = newModel('', nextKey++, 'manual')
  models.value = [...models.value, model]
  await focusModel(model)
}
function openSelection(event: MouseEvent): void {
  if (props.disabled || !props.canDiscover) return
  trigger = event.currentTarget as HTMLElement
  choosing.value = true
}
async function closeSelection(): Promise<void> {
  choosing.value = false
  emit('cancelDiscovery')
  await nextTick()
  if (trigger?.isConnected) trigger.focus({ preventScroll: true })
}
function addCandidates(candidates: ModelCandidate[]): void {
  if (props.disabled) return
  reserveKeys()
  models.value = [
    ...models.value,
    ...candidates
      .filter((candidate) => !routes.value.has(candidate.id))
      .map((candidate) => newModel(candidate.id, nextKey++, 'discovery')),
  ]
  void closeSelection()
}
function updateRow(key: number, patch: Partial<Pick<GroupDraftModel, 'id'>>): void {
  models.value = models.value.map((model) =>
    model.key === key ? { ...model, ...patch, origin: 'manual' as const } : model,
  )
}
defineExpose({
  focusFirstInvalid: async () => {
    const model = orderedModels.value.find((item) => errors.value.has(item.key))
    if (model) await focusModel(model, errors.value.get(model.key)?.column ?? 'id')
  },
})
useLoadingActivity(() => filtering.value || props.loading)
</script>

<template>
  <section
    class="modern-create-models"
    :class="{ 'modern-create-models--list': layout === 'list' }"
    :aria-label="t('groupCreate.models')"
  >
    <div class="modern-create-model-heading">
      <AppTextField
        v-if="layout === 'list'"
        v-model="search"
        class="modern-create-model-search"
        :label="t('modelSelection.searchSelected')"
        label-hidden
        :placeholder="t('modelSelection.searchSelected')"
        :icon="Search"
        :loading="feedback"
        type="search"
        size="sm"
      />
      <h3 v-else>
        {{ t('groupCreate.models') }} <span>{{ n(models.length) }}</span>
      </h3>
      <div class="modern-create-model-tools">
        <AppButton
          v-if="discoverySupported"
          :icon="ListChecks"
          :variant="layout === 'list' ? 'outline' : 'brand'"
          size="sm"
          :disabled="disabled || !canDiscover"
          @click="openSelection"
          >{{ t('modelSelection.title') }}</AppButton
        >
        <slot name="actions" />
        <AppButton :icon="Plus" variant="ghost" size="sm" :disabled="disabled" @click="addManual">{{
          t('groupCreate.manualModel')
        }}</AppButton>
      </div>
    </div>
    <AppTextField
      v-if="layout !== 'list' && (models.length > 5 || search)"
      v-model="search"
      :label="t('modelSelection.searchSelected')"
      label-hidden
      :placeholder="t('modelSelection.searchSelected')"
      :icon="Search"
      :loading="feedback"
      type="search"
    />
    <AppListFrame
      ref="list"
      :label="t('groupCreate.models')"
      :flow="layout !== 'list'"
      :loading="filtering"
    >
      <template v-if="models.length" #header>
        <div class="modern-create-model-labels" aria-hidden="true">
          <span>{{ t('groupCreate.modelID') }}</span><span>{{ t('groupCreate.alias') }}</span
          ><span>{{ t('groupCreate.claudeAdapter') }}</span>
        </div>
      </template>
      <AppCollectionState
        v-if="layout === 'list' && !rows.length"
        :title="t(models.length ? 'modelSelection.empty' : 'groupCreate.modelsOptional')"
      />
      <p v-else-if="!rows.length" class="modern-create-model-empty">
        {{ t(models.length ? 'modelSelection.empty' : 'groupCreate.modelsOptional') }}
      </p>
      <div v-else class="modern-create-model-rows">
        <div
          v-for="{ model, errors: rowErrors } in rows"
          :key="model.key"
          class="modern-create-model-row"
        >
          <AppTextField
            :ref="(element) => fieldRef(model.key, 'id', element)"
            :model-value="model.id"
            :label="t('groupCreate.modelID')"
            label-hidden
            :disabled="disabled"
            :error="rowErrors.id || undefined"
            autocomplete="off"
            spellcheck="false"
            size="sm"
            @update:model-value="updateRow(model.key, { id: $event })"
          />
          <div class="modern-create-model-alias">
            <AppTagInput
              :ref="(element) => fieldRef(model.key, 'alias', element)"
              :model-value="visibleAliases(model.aliases)"
              :label="t('groupCreate.alias')"
              :placeholder="t('groupCreate.aliasPlaceholder')"
              :remove-label="(alias: string) => t('groupCreate.removeAlias', { alias })"
              :disabled="disabled"
              :invalid="Boolean(rowErrors.alias)"
              :described-by="rowErrors.alias ? `${instanceId}-alias-error-${model.key}` : undefined"
              autocomplete="off"
              spellcheck="false"
              @update:model-value="models = setAliases(models, model.key, $event)"
            />
            <p
              v-if="rowErrors.alias"
              :id="`${instanceId}-alias-error-${model.key}`"
              class="modern-create-model-error"
              role="alert"
            >
              {{ rowErrors.alias }}
            </p>
          </div>
          <div class="modern-create-model-claude">
            <AppSwitch
              :ref="(element) => fieldRef(model.key, 'claude', element)"
              :model-value="hasClaudeAdapter(model.aliases)"
              :label="
                t('groupCreate.claudeAdapterFor', {
                  id: model.id || t('groupCreate.modelID'),
                })
              "
              size="sm"
              :disabled="disabled"
              @update:model-value="models = setClaudeAdapter(models, model.key, $event)"
            />
            <p
              v-if="rowErrors.claude"
              :id="`${instanceId}-claude-error-${model.key}`"
              class="modern-create-model-error"
              role="alert"
            >
              {{ rowErrors.claude }}
            </p>
          </div>
          <AppIconButton
            :icon="Trash2"
            :label="t('groupCreate.removeModel', { name: model.id || t('groupCreate.modelID') })"
            size="sm"
            :disabled="disabled"
            @click="models = models.filter((item) => item.key !== model.key)"
          />
          <div class="modern-create-model-evidence">
            <ModelSourceBadges
              v-if="
                model.origin === 'manual' || candidatesByID.get(model.id.trim())?.sources?.length
              "
              :sources="candidatesByID.get(model.id.trim())?.sources"
              :manual="model.origin === 'manual'"
            />
            <ModelPriceBadge
              :candidate="
                candidatesByID.get(model.id.trim()) ?? configuredPricing?.get(model.id.trim())
              "
            />
          </div>
        </div>
      </div>
      <template v-if="layout === 'list' || models.length > 10" #footer>
        <AppPagination
          v-model:page="page"
          v-model:page-size="pageSize"
          mode="total"
          :total="filtered.length"
          :page-sizes="[10, 20, 50]"
          :disabled="disabled"
          :pending="feedback"
        />
      </template>
    </AppListFrame>
  </section>
  <ModelSelectionDialog
    v-if="choosing"
    :candidates="candidates"
    :current="routes"
    :loading="loading"
    :error="discoveryError"
    @close="closeSelection"
    @refresh="emit('discover')"
    @confirm="addCandidates"
  />
</template>

<style scoped>
.modern-create-models {
  display: grid;
  gap: var(--modern-space-3);
  min-width: 0;
}
.modern-create-models--list {
  display: flex;
  flex: 1;
  min-height: 0;
  flex-direction: column;
}
.modern-create-model-heading,
.modern-create-model-tools {
  display: flex;
  align-items: center;
  gap: var(--modern-space-2);
}
.modern-create-model-heading {
  flex-wrap: wrap;
  flex: none;
  padding-block: var(--modern-space-1);
}
.modern-create-model-heading h3 {
  font-size: var(--modern-font-size-body);
  font-weight: var(--modern-weight-semibold);
}
.modern-create-model-heading h3 span {
  color: var(--modern-muted);
  margin-left: var(--modern-space-1);
  font-weight: var(--modern-weight-regular);
}
.modern-create-model-search {
  flex: 1 1 180px;
  width: 180px;
  min-width: 160px;
  max-width: 280px;
}
.modern-create-model-tools {
  flex: 0 1 auto;
  margin-left: auto;
  justify-content: flex-end;
  flex-wrap: wrap;
}
.modern-create-models--list .modern-create-model-heading {
  display: grid;
  grid-template-columns: minmax(0, 1fr) max-content;
}
.modern-create-models--list .modern-create-model-search {
  width: 100%;
  min-width: 0;
  max-width: none;
}
.modern-create-models--list .modern-create-model-tools {
  flex-wrap: nowrap;
  margin-left: 0;
}
@container modern-workspace-panel (max-width: 460px) {
  .modern-create-models--list .modern-create-model-heading {
    grid-template-columns: minmax(0, 1fr);
  }
  .modern-create-models--list .modern-create-model-tools {
    flex-wrap: wrap;
  }
}
.modern-create-model-labels,
.modern-create-model-row {
  display: grid;
  grid-template-columns: minmax(0, 1.1fr) minmax(0, 1.4fr) max-content var(--modern-control-sm);
  gap: var(--modern-space-2);
  align-items: start;
}
.modern-create-model-labels {
  color: var(--modern-muted);
  font-size: var(--modern-font-size-small);
  padding: 0 var(--modern-space-1) var(--modern-space-2);
}
.modern-create-model-rows {
  display: grid;
  padding: var(--modern-space-1);
  gap: var(--modern-space-3);
}
/* 别名列可换行堆叠多个 tag，开关列只放一个 AppSwitch；两列各自承载分列错误文本。 */
.modern-create-model-alias,
.modern-create-model-claude {
  display: grid;
  min-width: 0;
  align-content: start;
  gap: var(--modern-space-1);
}
.modern-create-model-claude {
  min-width: max-content;
}
.modern-create-model-error {
  color: var(--modern-danger);
  font-size: var(--modern-font-size-small);
  line-height: var(--modern-leading-body);
  overflow-wrap: anywhere;
}
.modern-create-model-evidence {
  grid-column: 1 / -1;
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--modern-space-2);
}
.modern-create-model-empty {
  color: var(--modern-muted);
  font-size: var(--modern-font-size-secondary);
}
.modern-create-models--list .modern-create-model-labels {
  border-bottom: var(--modern-line-width) solid var(--modern-border);
}
.modern-create-models--list .modern-create-model-rows {
  padding-block: 0 var(--modern-space-3);
  gap: 0;
}
.modern-create-models--list .modern-create-model-row {
  padding: var(--modern-space-3) 0;
  border-bottom: var(--modern-line-width) solid var(--modern-border);
  row-gap: var(--modern-space-1-5);
}
@media (max-width: 760px) {
  .modern-create-model-labels {
    display: none;
  }
  .modern-create-model-row {
    grid-template-columns:
      minmax(0, 1.1fr) minmax(0, 1.4fr) max-content
      var(--modern-touch-target);
    column-gap: var(--modern-space-1);
  }
}
</style>
