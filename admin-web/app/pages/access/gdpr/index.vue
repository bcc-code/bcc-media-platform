<script setup lang="ts">
definePageMeta({ middleware: 'superuser' })

const { t } = useI18n()
const { accessTabs } = useNav()
const { formatGraphQLError } = useGraphQLError()
const { formatDateTime } = useFormat()
const toaster = useToast()
const confirm = useConfirm()
const { findUser, isBlocked, scrubUser, unblockUser } = useGdpr()

useHead({ title: () => t('access.gdpr.title') })

const query = ref('')
const searching = ref(false)
const searched = ref(false)
const results = ref<{ id: string; blocked: boolean }[]>([])

async function handleSearch() {
  const q = query.value.trim()
  if (!q) return
  searching.value = true
  const res = await findUser(q)
  searching.value = false
  if (res.error) {
    toaster.value.error(formatGraphQLError(res.error))
    return
  }
  results.value = res.users
  searched.value = true
}

// The id to scrub; a manually entered id also covers people with no stored data yet.
const scrubOpen = ref(false)
const scrubId = ref('')
const scrubConfirmation = ref('')
const scrubNote = ref('')
const scrubbing = ref(false)

function openScrub(id: string) {
  scrubId.value = id
  scrubConfirmation.value = ''
  scrubNote.value = ''
  scrubOpen.value = true
}

const canScrub = computed(
  () =>
    scrubId.value.trim() !== '' &&
    scrubConfirmation.value.trim() === scrubId.value.trim()
)

async function handleScrub() {
  if (!canScrub.value) return
  scrubbing.value = true
  const { result, error } = await scrubUser(
    scrubId.value.trim(),
    scrubNote.value
  )
  scrubbing.value = false
  if (error) {
    toaster.value.error(formatGraphQLError(error))
    return
  }
  scrubOpen.value = false
  results.value = []
  searched.value = false
  query.value = ''
  toaster.value.success({
    title: t('access.gdpr.toast.scrubbedTitle'),
    description: t('access.gdpr.toast.scrubbedDescription', {
      rows: result?.deletedRows ?? 0,
      profiles: result?.profilesDeleted ?? 0
    })
  })
  refetch()
}

const checkId = ref('')
const checkResult = ref<boolean | null>(null)

async function handleCheck() {
  const id = checkId.value.trim()
  if (!id) return
  const res = await isBlocked(id)
  if (res.error) {
    toaster.value.error(formatGraphQLError(res.error))
    return
  }
  checkResult.value = res.blocked
}

watch(checkId, () => (checkResult.value = null))

const page = ref(0)
const { blockedUsers, total, fetching, error, refetch } = useBlockedUsers(page)
const pageCount = computed(() =>
  Math.max(1, Math.ceil(total.value / blockedUsersPageSize))
)

async function handleUnblock(id: string) {
  const ok = await confirm({
    title: t('access.gdpr.unblock.title'),
    description: t('access.gdpr.unblock.description'),
    confirmLabel: t('access.gdpr.unblock.confirm'),
    cancelLabel: t('common.cancel'),
    intent: 'danger'
  })
  if (!ok) return
  const res = await unblockUser(id)
  if (res.error) {
    toaster.value.error(formatGraphQLError(res.error))
    return
  }
  toaster.value.success({ title: t('access.gdpr.toast.unblockedTitle') })
  refetch()
}

const resultColumns = computed(() => [
  t('access.gdpr.columns.id'),
  t('access.gdpr.columns.status'),
  ''
])
const blockedColumns = computed(() => [
  t('access.gdpr.columns.blockedAt'),
  t('access.gdpr.columns.blockedBy'),
  t('access.gdpr.columns.note'),
  ''
])
</script>

<template>
  <div class="flex max-w-5xl flex-col gap-8">
    <div class="flex items-center justify-between gap-4">
      <h1 class="sr-only">{{ t('access.gdpr.title') }}</h1>
      <DesignTabs :items="accessTabs" />
      <DesignButton
        intent="danger"
        variant="secondary"
        icon="tabler:user-x"
        @click="openScrub('')"
      >
        {{ t('access.gdpr.scrubById') }}
      </DesignButton>
    </div>

    <DesignBanner variant="warning" icon="tabler:alert-triangle">
      <div>
        <p>{{ t('access.gdpr.intro') }}</p>
        <p class="mt-2">{{ t('access.gdpr.outOfScope') }}</p>
      </div>
    </DesignBanner>

    <section class="flex flex-col gap-4">
      <h2 class="text-title-2 text-text-default">
        {{ t('access.gdpr.search.title') }}
      </h2>
      <form class="flex items-end gap-3" @submit.prevent="handleSearch">
        <DesignInput
          v-model="query"
          class="flex-1"
          :label="t('access.gdpr.search.label')"
          :placeholder="t('access.gdpr.search.placeholder')"
          icon="tabler:search"
        />
        <DesignButton type="submit" :loading="searching">
          {{ t('access.gdpr.search.button') }}
        </DesignButton>
      </form>

      <DesignTable
        v-if="searched"
        :columns="resultColumns"
        :empty="
          results.length === 0 ? t('access.gdpr.search.empty') : undefined
        "
      >
        <tr v-for="u in results" :key="u.id" class="border-border-1 border-t">
          <td class="text-body-3 text-text-default px-4 py-3 font-mono">
            {{ u.id }}
          </td>
          <td class="px-4 py-3">
            <DesignBadge
              :variant="u.blocked ? 'error' : 'neutral'"
              :label="
                u.blocked
                  ? t('access.gdpr.status.blocked')
                  : t('access.gdpr.status.active')
              "
            />
          </td>
          <td class="px-4 py-3 text-right">
            <DesignButton
              size="small"
              intent="danger"
              icon="tabler:user-x"
              @click="openScrub(u.id)"
            >
              {{ t('access.gdpr.scrub.button') }}
            </DesignButton>
          </td>
        </tr>
      </DesignTable>
    </section>

    <section class="flex flex-col gap-4">
      <h2 class="text-title-2 text-text-default">
        {{ t('access.gdpr.blocked.title') }}
      </h2>

      <form class="flex items-end gap-3" @submit.prevent="handleCheck">
        <DesignInput
          v-model="checkId"
          class="flex-1"
          :label="t('access.gdpr.check.label')"
          :helper-text="
            checkResult === null
              ? undefined
              : checkResult
                ? t('access.gdpr.check.blocked')
                : t('access.gdpr.check.notBlocked')
          "
        />
        <DesignButton type="submit" variant="secondary">
          {{ t('access.gdpr.check.button') }}
        </DesignButton>
      </form>

      <DesignLoadingState v-if="fetching && blockedUsers.length === 0" />

      <DesignErrorState
        v-else-if="error"
        :title="formatGraphQLError(error).title"
        :description="formatGraphQLError(error).description"
      >
        <template #action>
          <DesignButton variant="secondary" @click="refetch">
            {{ t('common.retry') }}
          </DesignButton>
        </template>
      </DesignErrorState>

      <template v-else>
        <DesignTable
          :columns="blockedColumns"
          :empty="
            blockedUsers.length === 0
              ? t('access.gdpr.blocked.empty')
              : undefined
          "
        >
          <tr
            v-for="b in blockedUsers"
            :key="b.id"
            class="border-border-1 border-t"
          >
            <td class="text-body-3 text-text-muted px-4 py-3 whitespace-nowrap">
              {{ formatDateTime(b.blockedAt) }}
            </td>
            <td class="text-body-3 text-text-default px-4 py-3">
              {{ b.blockedBy }}
            </td>
            <td class="text-body-3 text-text-muted px-4 py-3">
              {{ b.note ?? '—' }}
            </td>
            <td class="px-4 py-3 text-right">
              <DesignButton
                size="small"
                variant="tertiary"
                @click="handleUnblock(b.id)"
              >
                {{ t('access.gdpr.unblock.button') }}
              </DesignButton>
            </td>
          </tr>
        </DesignTable>

        <div
          v-if="total > blockedUsersPageSize"
          class="flex items-center justify-end gap-3"
        >
          <span class="text-body-3 text-text-muted">
            {{
              t('access.auditLog.pageOf', { page: page + 1, pages: pageCount })
            }}
          </span>
          <DesignButton
            variant="secondary"
            size="small"
            icon="tabler:chevron-left"
            :disabled="page === 0"
            :aria-label="t('access.auditLog.previous')"
            @click="page--"
          />
          <DesignButton
            variant="secondary"
            size="small"
            icon="tabler:chevron-right"
            :disabled="page + 1 >= pageCount"
            :aria-label="t('access.auditLog.next')"
            @click="page++"
          />
        </div>
      </template>
    </section>

    <DesignDialog
      v-model:open="scrubOpen"
      :title="t('access.gdpr.scrub.title')"
      :description="t('access.gdpr.scrub.description')"
    >
      <template #default="{ initialFocus }">
        <form class="mt-5 flex flex-col gap-4" @submit.prevent="handleScrub">
          <DesignInput
            v-model="scrubId"
            :label="t('access.gdpr.scrub.idLabel')"
            :helper-text="t('access.gdpr.scrub.idHelper')"
          />
          <DesignInput
            v-model="scrubConfirmation"
            :label="t('access.gdpr.scrub.confirmLabel')"
            :invalid="scrubConfirmation !== '' && !canScrub"
          />
          <DesignTextarea
            v-model="scrubNote"
            :rows="2"
            :label="t('access.gdpr.scrub.noteLabel')"
            :helper-text="t('access.gdpr.scrub.noteHelper')"
          />
          <div class="flex justify-end gap-2">
            <DesignButton
              :ref="initialFocus"
              variant="tertiary"
              @click="scrubOpen = false"
            >
              {{ t('common.cancel') }}
            </DesignButton>
            <DesignButton
              type="submit"
              intent="danger"
              :disabled="!canScrub"
              :loading="scrubbing"
            >
              {{ t('access.gdpr.scrub.confirm') }}
            </DesignButton>
          </div>
        </form>
      </template>
    </DesignDialog>
  </div>
</template>
