<script setup lang="ts">
import { onBeforeUnmount, reactive, ref } from 'vue'
import {
  Add16,
  Folder16,
  Renew16,
  Search16,
  SettingsAdjust16,
  TrashCan16,
  View16,
} from '@carbon/icons-vue'

import {
  AppMark,
  ConfirmAction,
  ConsolePanel,
  CopyButton,
  EmptyState,
  IconButton,
  LoadingSkeleton,
  PageHeader,
  StatusNotice,
  TabBox,
  TextField,
  UserAvatar,
} from '../../src'
import type { ConsoleTab, NoticeItem } from '../../src'
import SpecEntry from '../components/SpecEntry.vue'

const form = reactive({
  workspace: 'aurora-labs',
  region: 'eu-central',
  slug: 'solar-drive',
  visibility: 'private',
  notes: '',
  tag: 'stable',
})
const search = ref('')
const peek = ref(false)
const secret = ref('snp_live_9f2c41d7')
const picture =
  'data:image/svg+xml;utf8,' +
  encodeURIComponent(
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect width="64" height="64" fill="#base-200"/><circle cx="32" cy="23" r="10" fill="#bac3ff"/><path d="M11 59c3-15 39-15 42 0z" fill="#bac3ff"/></svg>',
  )

const tabs: ConsoleTab[] = [
  { key: 'overview', label: 'Overview' },
  { key: 'releases', label: 'Releases' },
  { key: 'keys', label: 'Keys' },
]
const activeTab = ref('overview')
const tabCopy: Record<string, string> = {
  overview:
    'A local switch: the active tab is pressed, the panel below changes in place, and the route stays put.',
  releases:
    'A route tab takes a `to` and renders a link with aria-current="page", so the page can be reloaded or shared.',
  keys: 'Both kinds wear the same rail; only the element and the ARIA state differ.',
}

const notices = ref<NoticeItem[]>([])
const timers = new Map<string, ReturnType<typeof setTimeout>>()
let nextId = 0

function pushNotice(tone: NoticeItem['tone']) {
  const id = `notice-${++nextId}`
  const message =
    tone === 'error' ? 'Upload key could not be revoked. Try again.' : 'Release published to stable.'
  notices.value = [...notices.value, { id, tone, message }]
  timers.set(
    id,
    setTimeout(() => dismissNotice(id), tone === 'error' ? 12000 : 5000),
  )
}

function dismissNotice(id: string) {
  const timer = timers.get(id)
  if (timer) {
    clearTimeout(timer)
    timers.delete(id)
  }
  notices.value = notices.value.filter((item) => item.id !== id)
}

onBeforeUnmount(() => {
  for (const timer of timers.values()) clearTimeout(timer)
})

type Overlay = 'none' | 'release' | 'channel'
const overlay = ref<Overlay>('none')
const overlayResult = ref<{ tone: 'success' | 'quiet'; text: string } | null>(null)

function settle(confirmed: boolean, done: string, dismissed: string) {
  overlayResult.value = { tone: confirmed ? 'success' : 'quiet', text: confirmed ? done : dismissed }
  overlay.value = 'none'
}
</script>

<template>
  <!-- 06 Actions -->
  <section id="actions" class="cat-section" data-nav>
    <header class="cat-section-head">
      <span class="cat-section-num">06</span>
      <div>
        <h2>Actions</h2>
        <p class="cat-section-lede">
          A button is a tonal rectangle: fill defines it, the 16 px corner is the only edge, and the
          press sinks it one pixel. One primary action per view.
        </p>
      </div>
    </header>

    <SpecEntry
      mark="06.1"
      title="Buttons"
      note="Use daisyUI's button classes over the shared .btn base. Outline is the soft variant, ghost is cancellation, error is destruction."
    >
      <div class="cat-stage cat-stack">
        <div class="cat-row">
          <button type="button" class="btn btn-primary">Save changes</button>
          <button type="button" class="btn btn-outline">Add passkey</button>
          <button type="button" class="btn btn-ghost">Cancel</button>
          <button type="button" class="btn btn-error">Delete key</button>
          <button type="button" class="btn btn-primary" disabled>Disabled</button>
        </div>
        <div class="cat-row">
          <button type="button" class="btn btn-primary btn-xs">btn-xs</button>
          <button type="button" class="btn btn-primary btn-sm">btn-sm</button>
          <button type="button" class="btn btn-primary">Default</button>
          <button type="button" class="btn btn-primary btn-lg">btn-lg</button>
          <button type="button" class="btn btn-ghost">
            <Add16 class="size-4" aria-hidden="true" />
            New pool
          </button>
        </div>
      </div>
    </SpecEntry>

    <SpecEntry
      mark="06.2"
      title="IconButton"
      note="The label is both the accessible name and the native tooltip. Text actions belong to forms, not to rows."
    >
      <div class="cat-stage cat-row">
        <IconButton label="Refresh pools">
          <Renew16 aria-hidden="true" />
        </IconButton>
        <IconButton label="Pool settings" size="sm">
          <SettingsAdjust16 aria-hidden="true" />
        </IconButton>
        <IconButton label="Remove tag" tone="danger">
          <TrashCan16 aria-hidden="true" />
        </IconButton>
        <IconButton label="Unavailable action" disabled>
          <View16 aria-hidden="true" />
        </IconButton>
      </div>
    </SpecEntry>

    <SpecEntry
      mark="06.3"
      title="CopyButton"
      note="The label names what is copied, so a page with six copy chips still reads correctly in a screen reader's control list."
    >
      <div class="cat-stage cat-key-row">
        <code class="cat-inline-code">snp_live_9f2c41d7</code>
        <CopyButton
          :value="'snp_live_9f2c41d7'"
          label="Copy API key"
          copied-label="Copied API key"
        />
      </div>
    </SpecEntry>
  </section>

  <!-- 07 Fields -->
  <section id="fields" class="cat-section" data-nav>
    <header class="cat-section-head">
      <span class="cat-section-num">07</span>
      <div>
        <h2>Fields</h2>
        <p class="cat-section-lede">
          One component for every form control. The caption sits on the value line at rest and rises
          into the notch on focus or value; focus is an inset ring in the signal color, so nothing moves.
        </p>
      </div>
    </header>

    <SpecEntry
      mark="07.1"
      title="Size tiers"
      note="Heights match the button tiers beside them: md 44, sm 40 (default), xs 32. Pick one tier per form."
    >
      <div class="cat-stage cat-grid">
        <TextField v-model="form.workspace" label="Workspace name" size="md" />
        <TextField v-model="form.region" label="Region" size="sm" />
        <TextField v-model="form.tag" label="Tag" size="xs" />
      </div>
    </SpecEntry>

    <SpecEntry
      mark="07.2"
      title="Label, value, and validation"
      note="A placeholder is an example, never a repeated label. Invalid tints the ring and the hint; warning tints only the hint."
    >
      <div class="cat-stage cat-field-grid">
        <TextField label="Email" type="email" placeholder="name@example.com" />
        <TextField
          v-model="form.slug"
          label="Slug"
          invalid
          hint="Use lowercase letters, numbers and dashes."
        />
        <TextField
          v-model="form.region"
          label="Region"
          hint="Moving a pool copies its data once."
          hint-tone="warning"
        />
        <TextField label="Provider" model-value="Stargate" disabled hint="Managed by the deployment." />
        <TextField v-model="form.visibility" as="select" label="Visibility">
          <option value="public">Public</option>
          <option value="unlisted">Unlisted</option>
          <option value="private">Private</option>
        </TextField>
        <TextField
          v-model="form.notes"
          as="textarea"
          label="Release notes"
          :rows="3"
          placeholder="What changed in this version?"
        />
      </div>
    </SpecEntry>

    <SpecEntry
      mark="07.3"
      title="Chrome fields"
      note="Fields without a caption set `bare`, take their name from aria-label, and sit in toolbars with the same well and focus ring."
    >
      <div class="cat-stage cat-stack">
        <div class="cat-field-row">
          <TextField
            v-model="search"
            bare
            aria-label="Search objects"
            placeholder="Search objects"
            :suffix-icon="Search16"
            root-class="min-w-0 flex-1"
          />
          <button type="button" class="btn btn-primary btn-sm">Search</button>
        </div>
        <TextField
          v-model="secret"
          :type="peek ? 'text' : 'password'"
          label="API key"
          control-class="font-mono"
          class="cat-raw-input"
        >
          <template #action>
            <button
              type="button"
              class="field-action"
              :aria-label="peek ? 'Hide API key' : 'Show API key'"
              :aria-pressed="peek"
              @click="peek = !peek"
            >
              <View16 aria-hidden="true" />
            </button>
          </template>
        </TextField>
      </div>
    </SpecEntry>

    <SpecEntry
      mark="07.4"
      title="Raw controls"
      note="A plain .input, .select or .textarea outside a form is aligned to the same well and ring, so no page needs a second field style."
    >
      <div class="cat-stage cat-row">
        <input class="input cat-raw-input" aria-label="Filter tags" placeholder="Filter tags" />
        <input class="input cat-raw-input" aria-label="Read-only identifier" value="pool-eu-01" disabled />
      </div>
    </SpecEntry>
  </section>

  <!-- 08 Data -->
  <section id="data" class="cat-section" data-nav>
    <header class="cat-section-head">
      <span class="cat-section-num">08</span>
      <div>
        <h2>Data</h2>
        <p class="cat-section-lede">
          A ledger is a stack of tinted row bars, not a ruled grid. Chips are the one inline token;
          notes are the one inline message block.
        </p>
      </div>
    </header>

    <SpecEntry
      mark="08.1"
      title="Ledger"
      note="Every table in a ConsolePanel is bled with .table-bleed. Columns read as numbers opt into tabular figures, which every ledger cell already takes."
    >
      <div class="cat-stage">
        <div class="cat-table-scroll">
          <table class="ledger">
            <thead>
              <tr>
                <th scope="col">Object</th>
                <th scope="col">Kind</th>
                <th scope="col">Size</th>
                <th scope="col"><span class="sr-only">Actions</span></th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>
                  <div class="flex items-center gap-2.5">
                    <AppMark :src="null" name="Aurora" :size="26" />
                    <span class="font-semibold text-base-content">aurora-drive</span>
                  </div>
                </td>
                <td><span class="chip">Folder</span></td>
                <td class="numeric">2.4 GB</td>
                <td>
                  <IconButton label="Remove aurora-drive" tone="danger">
                    <TrashCan16 aria-hidden="true" />
                  </IconButton>
                </td>
              </tr>
              <tr>
                <td>
                  <div class="flex items-center gap-2.5">
                    <AppMark :src="null" name="Nightly" :size="26" />
                    <span class="font-semibold text-base-content">nightly-backup.tar.zst</span>
                  </div>
                </td>
                <td><span class="chip">Archive</span></td>
                <td class="numeric">812 MB</td>
                <td>
                  <IconButton label="Remove nightly-backup.tar.zst" tone="danger">
                    <TrashCan16 aria-hidden="true" />
                  </IconButton>
                </td>
              </tr>
              <tr>
                <td>
                  <div class="flex items-center gap-2.5">
                    <AppMark :src="null" name="Release" :size="26" />
                    <span class="font-semibold text-base-content">release-signing.pub</span>
                  </div>
                </td>
                <td><span class="chip">Key</span></td>
                <td class="numeric">1.2 KB</td>
                <td>
                  <IconButton label="Remove release-signing.pub" tone="danger">
                    <TrashCan16 aria-hidden="true" />
                  </IconButton>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </SpecEntry>

    <SpecEntry
      mark="08.2"
      title="Chips and notes"
      note="Selection lights a chip with the signal tint. A note carries its tone through a tinted block, never a left rule or a stray sentence."
    >
      <div class="cat-stage cat-stack">
        <div class="cat-row">
          <span class="chip">All kinds</span>
          <span class="chip chip-active">Documents</span>
          <span class="chip">Images<span class="chip-count">24</span></span>
          <span class="chip">Archives</span>
        </div>
        <div class="cat-stack">
          <p class="note note-success" style="margin: 0">Release published to stable.</p>
          <p class="note note-warning" style="margin: 0">This upload key expires in three days.</p>
          <p class="note note-error" style="margin: 0">Transfer failed. Check the node and try again.</p>
          <p class="note note-quiet" style="margin: 0">Deletion dismissed. Nothing changed.</p>
        </div>
      </div>
    </SpecEntry>
  </section>

  <!-- 09 Surfaces -->
  <section id="surfaces" class="cat-section" data-nav>
    <header class="cat-section-head">
      <span class="cat-section-num">09</span>
      <div>
        <h2>Surfaces</h2>
        <p class="cat-section-lede">
          Blocks, not rules: regions are separated by tone and space. Panels group; the page header
          anchors; the tab rail moves between sections; the empty state offers the next action.
        </p>
      </div>
    </header>

    <SpecEntry
      mark="09.1"
      title="ConsolePanel"
      note="The only grouped-region shell. Never nest a bordered card inside it; use tone and spacing."
    >
      <div class="cat-stage cat-grid-2">
        <ConsolePanel
          title="Storage pools"
          description="Where objects can live on this account"
          note="3 pools"
          :icon="Folder16"
        >
          <p class="voice" style="margin: 0">
            One pool sits on the local node; two replicate nightly to the remote site.
          </p>
          <template #footer>
            <button type="button" class="btn btn-ghost btn-xs">Manage pools</button>
          </template>
        </ConsolePanel>
        <ConsolePanel
          title="Danger zone"
          description="Removing the account deletes every index and key"
          tone="danger"
        >
          <button type="button" class="btn btn-error btn-sm">Delete account</button>
        </ConsolePanel>
      </div>
    </SpecEntry>

    <SpecEntry
      mark="09.2"
      title="PageHeader"
      note="One title per route. The description explains the job; actions sit opposite and wrap below when space runs out."
    >
      <div class="cat-stage">
        <PageHeader
          title="Storage"
          description="Volumes, pools, and the objects that sit on them. Every figure counts objects the index has seen."
        >
          <template #meta>
            <p class="mt-3.5 text-2xs text-faint">Updated 2 minutes ago</p>
          </template>
          <template #actions>
            <button type="button" class="btn btn-primary btn-sm">
              <Add16 class="size-4" aria-hidden="true" />
              New pool
            </button>
          </template>
        </PageHeader>
      </div>
    </SpecEntry>

    <SpecEntry
      mark="09.3"
      title="TabBox"
      note="One rail for route tabs and local switches. The strip reveals the active tab when the selection or the width changes."
    >
      <div class="cat-stage cat-stack">
        <div>
          <TabBox
            :tabs="tabs"
            :active="activeTab"
            label="Storage sections"
            flush
            @select="activeTab = $event"
          />
          <p class="cat-note-line">{{ tabCopy[activeTab] }}</p>
        </div>
      </div>
    </SpecEntry>

    <SpecEntry
      mark="09.4"
      title="EmptyState"
      note="An empty region is an invitation. The default slot holds the action that fills it."
    >
      <div class="cat-stage cat-grid-2">
        <EmptyState
          :icon="Folder16"
          title="No releases yet"
          body="Publish a version to make it available to clients."
        >
          <button type="button" class="btn btn-primary btn-sm">New release</button>
        </EmptyState>
        <EmptyState title="No filters applied" />
      </div>
    </SpecEntry>
  </section>

  <!-- 10 Feedback -->
  <section id="feedback" class="cat-section" data-nav>
    <header class="cat-section-head">
      <span class="cat-section-num">10</span>
      <div>
        <h2>Feedback</h2>
        <p class="cat-section-lede">
          Action results float above the page; loading stands in with the exact shape of what is
          arriving. Inline notes stay for content that failed to load and for field validation.
        </p>
      </div>
    </header>

    <SpecEntry
      mark="10.1"
      title="StatusNotice"
      note="Floats bottom center above dialogs. Errors announce assertively and stay 12 s; confirmations stay 5 s. Every item can be dismissed."
    >
      <div class="cat-stage cat-row">
        <button type="button" class="btn btn-primary btn-sm" @click="pushNotice('success')">
          Show confirmation
        </button>
        <button type="button" class="btn btn-outline btn-sm" @click="pushNotice('error')">
          Show error
        </button>
      </div>
      <StatusNotice
        :items="notices"
        dismiss-label="Dismiss notification"
        @dismiss="dismissNotice"
      />
    </SpecEntry>

    <SpecEntry
      mark="10.2"
      title="LoadingSkeleton"
      note="Bars are aria-hidden, carry no text, and hold the same row height and column count as the loaded state."
    >
      <div class="cat-stage cat-grid">
        <div>
          <p class="cat-label">columns · header</p>
          <LoadingSkeleton :rows="3" :columns="[3, 2, 1]" header />
        </div>
        <div>
          <p class="cat-label">rows</p>
          <LoadingSkeleton variant="rows" :rows="2" />
        </div>
        <div>
          <p class="cat-label">feed</p>
          <LoadingSkeleton variant="feed" :rows="2" />
        </div>
      </div>
    </SpecEntry>
  </section>

  <!-- 11 Overlays -->
  <section id="overlays" class="cat-section" data-nav>
    <header class="cat-section-head">
      <span class="cat-section-num">11</span>
      <div>
        <h2>Overlays</h2>
        <p class="cat-section-lede">
          Destructive and irreversible steps confirm before they act. The dialog repeats the verb on
          its button, so the title, body and action never disagree.
        </p>
      </div>
    </header>

    <SpecEntry
      mark="11.1"
      title="ConfirmAction"
      note="A native dialog: top layer, focus containment and Escape come from the browser. Mount to open, unmount to close."
    >
      <div class="cat-stage cat-stack">
        <div class="cat-row">
          <button type="button" class="btn btn-error btn-sm" @click="overlay = 'release'">
            Delete release
          </button>
          <button type="button" class="btn btn-outline btn-sm" @click="overlay = 'channel'">
            Pause channel
          </button>
        </div>
        <p
          v-if="overlayResult"
          class="note"
          :class="overlayResult.tone === 'success' ? 'note-success' : 'note-quiet'"
          role="status"
          style="margin: 0"
        >
          {{ overlayResult.text }}
        </p>
      </div>

      <ConfirmAction
        v-if="overlay === 'release'"
        title="Delete release"
        body="Clients downloading 2.4.0 will fail to resolve it. This cannot be undone."
        action="Delete release"
        tone="error"
        cancel-label="Cancel"
        @confirm="settle(true, 'Release 2.4.0 deleted.', '')"
        @cancel="settle(false, '', 'Deletion dismissed. Nothing changed.')"
      />
      <ConfirmAction
        v-if="overlay === 'channel'"
        title="Pause channel"
        body="New downloads stop until you resume the channel. Existing links keep working."
        action="Pause channel"
        cancel-label="Cancel"
        @confirm="settle(true, 'Channel paused.', '')"
        @cancel="settle(false, '', 'Pause dismissed. The channel is still live.')"
      />
    </SpecEntry>
  </section>

  <!-- 12 Identity -->
  <section id="identity" class="cat-section" data-nav>
    <header class="cat-section-head">
      <span class="cat-section-num">12</span>
      <div>
        <h2>Identity</h2>
        <p class="cat-section-lede">
          A missing or broken picture falls back to initials or a monogram, then to a neutral glyph.
          A stale file reference never leaves a hole in a row or card.
        </p>
      </div>
    </header>

    <SpecEntry
      mark="12.1"
      title="UserAvatar"
      note="Round for people and publishers. The failure latch is keyed on the URL, so a replaced picture retries."
    >
      <div class="cat-stage cat-row" style="gap: 20px">
        <div>
          <UserAvatar name="Ada Lovelace" :src="picture" size="xs" />
          <p class="cat-label" style="margin-top: 8px">xs · picture</p>
        </div>
        <div>
          <UserAvatar name="Grace Hopper" size="sm" />
          <p class="cat-label" style="margin-top: 8px">sm · initials</p>
        </div>
        <div>
          <UserAvatar name="Linus Torvalds" size="md" />
          <p class="cat-label" style="margin-top: 8px">md · initials</p>
        </div>
        <div>
          <UserAvatar size="lg" />
          <p class="cat-label" style="margin-top: 8px">lg · glyph</p>
        </div>
        <div>
          <UserAvatar name="Solar Network" size="md" square />
          <p class="cat-label" style="margin-top: 8px">square</p>
        </div>
      </div>
    </SpecEntry>

    <SpecEntry
      mark="12.2"
      title="AppMark"
      note="Chip corners by default, mark corners for list rows, round for a service. Size is in pixels."
    >
      <div class="cat-stage cat-row" style="gap: 20px">
        <div>
          <AppMark name="Solar Drive" :src="picture" :size="44" shape="chip" />
          <p class="cat-label" style="margin-top: 8px">chip · 44</p>
        </div>
        <div>
          <AppMark name="Orbit" :size="32" shape="mark" />
          <p class="cat-label" style="margin-top: 8px">mark · 32</p>
        </div>
        <div>
          <AppMark name="Nightly" :size="40" shape="round" />
          <p class="cat-label" style="margin-top: 8px">round · 40</p>
        </div>
        <div>
          <AppMark :size="44" shape="chip" />
          <p class="cat-label" style="margin-top: 8px">glyph fallback</p>
        </div>
      </div>
    </SpecEntry>
  </section>
</template>
