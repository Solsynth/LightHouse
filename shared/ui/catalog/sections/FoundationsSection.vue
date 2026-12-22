<script setup lang="ts">
import SpecEntry from '../components/SpecEntry.vue'
import {
  curvePath,
  motionCurves,
  radii,
  spacingSteps,
  stateTokens,
  surfaceTokens,
  typeRoles,
} from '../data'
</script>

<template>
  <section id="color" class="cat-section" data-nav>
    <header class="cat-section-head">
      <span class="cat-section-num">01</span>
      <div>
        <h2>Color</h2>
        <p class="cat-section-lede">
          One ramp read at two ends. The neutrals carry the lavender cast of the seed, never blue-gray
          and never warm; the single signal color is spent on actions and the current location.
        </p>
      </div>
    </header>

    <SpecEntry
      mark="01.1"
      title="Surfaces and text"
      note="Every surface is a tonal step. Reach for a token, because the value repaints when the theme changes."
    >
      <div class="cat-table-scroll">
        <table class="ledger">
          <thead>
            <tr>
              <th scope="col">Role</th>
              <th scope="col" class="text-right">Dark</th>
              <th scope="col" class="text-right">Light</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="token in surfaceTokens" :key="token.token">
              <td>
                <span class="font-semibold text-base-content">{{ token.role }}</span>
                <code class="cat-token">{{ token.token }}</code>
              </td>
              <td>
                <span class="cat-swatch-cell">
                  <span class="cat-swatch" :style="{ background: token.dark }" />
                  <code class="cat-hex">{{ token.dark }}</code>
                </span>
              </td>
              <td>
                <span class="cat-swatch-cell">
                  <span class="cat-swatch" :style="{ background: token.light }" />
                  <code class="cat-hex">{{ token.light }}</code>
                </span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </SpecEntry>

    <SpecEntry
      mark="01.2"
      title="Signal and state"
      note="Semantic colors are tints or text inside a tinted shape. No hue outside this list is spent on decoration."
    >
      <div class="cat-table-scroll">
        <table class="ledger">
          <thead>
            <tr>
              <th scope="col">Role</th>
              <th scope="col" class="text-right">Dark</th>
              <th scope="col" class="text-right">Light</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="token in stateTokens" :key="token.token">
              <td>
                <span class="font-semibold text-base-content">{{ token.role }}</span>
                <code class="cat-token">{{ token.token }}</code>
              </td>
              <td>
                <span class="cat-swatch-cell">
                  <span class="cat-swatch" :style="{ background: token.dark }" />
                  <code class="cat-hex">{{ token.dark }}</code>
                </span>
              </td>
              <td>
                <span class="cat-swatch-cell">
                  <span class="cat-swatch" :style="{ background: token.light }" />
                  <code class="cat-hex">{{ token.light }}</code>
                </span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </SpecEntry>
  </section>

  <section id="type" class="cat-section" data-nav>
    <header class="cat-section-head">
      <span class="cat-section-num">02</span>
      <div>
        <h2>Type</h2>
        <p class="cat-section-lede">
          Nunito is the interface and the voice. IBM Plex Mono is reserved for strings a person checks
          character by character: secrets, slugs, hashes, versions.
        </p>
      </div>
    </header>

    <SpecEntry
      mark="02.1"
      title="Two faces, two jobs"
      note="Never set prose in mono, and never ship a second display face. Figures share a column through .numeric."
    >
      <div class="cat-stage cat-type-specimen">
        <div class="cat-type-display-row">
          <p class="cat-display">Read state,<br />not decoration.</p>
          <div class="cat-type-aside">
            <p class="cat-type-aa">Aa</p>
            <p class="cat-type-meta">
              Nunito 400 · 600 · 700 · 800<br />
              IBM Plex Mono 400 · 500
            </p>
          </div>
        </div>
        <p class="voice" style="max-width: 56ch; margin: 0">
          Guidance, descriptions and empty states speak in the human voice: Nunito at 14 px, one step
          dimmer than the interface around it.
        </p>
        <p class="cat-machine-line">release-2026.12.22 · sha256:5c1e9a7f4b2d · 2.4 GB</p>
      </div>
    </SpecEntry>

    <SpecEntry
      mark="02.2"
      title="Roles"
      note="One scale, set once. Page titles appear once per route; labels stay at 11 px and never fall below the contrast floor."
    >
      <div class="cat-stage cat-type-roles">
        <div v-for="role in typeRoles" :key="role.role" class="cat-type-row">
          <div>
            <p class="cat-type-role">{{ role.role }}</p>
            <p class="cat-type-spec">{{ role.spec }}</p>
          </div>
          <p :class="role.cls">{{ role.sample }}</p>
        </div>
      </div>
    </SpecEntry>
  </section>

  <section id="geometry" class="cat-section" data-nav>
    <header class="cat-section-head">
      <span class="cat-section-num">03</span>
      <div>
        <h2>Geometry</h2>
        <p class="cat-section-lede">
          Roundness is a family, not a per-page choice. Radii and spacing come from tokens; raw
          <code class="cat-inline-code">rounded-[Npx]</code> values do not belong in a view.
        </p>
      </div>
    </header>

    <SpecEntry
      mark="03.1"
      title="Corner radius"
      note="Solian's scale, read at desktop distance. A button is a 16 px rectangle, never a capsule."
    >
      <div class="cat-stage">
        <div class="cat-radii">
          <div
            v-for="radius in radii"
            :key="radius.token"
            class="cat-radii-item"
            :style="{ borderRadius: `${radius.px}px` }"
          >
            <div class="cat-radii-head">
              <span class="cat-radii-name">{{ radius.name }}</span>
              <span class="cat-radii-px">{{ radius.px }}</span>
            </div>
            <div class="cat-radii-tile" aria-hidden="true" />
            <p class="cat-radii-use">{{ radius.use }}</p>
            <code class="cat-mark">{{ radius.token }}</code>
          </div>
        </div>
      </div>
    </SpecEntry>

    <SpecEntry
      mark="03.2"
      title="Spacing"
      note="One 4 px unit. Prefer gaps to nested borders; the named steps are what page chrome actually uses."
    >
      <div class="cat-stage cat-stack">
        <div v-for="step in spacingSteps" :key="step.name" class="cat-space-row">
          <span class="cat-space-name">{{ step.name }}</span>
          <span><span class="cat-space-bar" :style="{ width: `${step.px * 5}px`, display: 'block' }" /></span>
          <span class="cat-space-val">{{ step.token }} · {{ step.px }}px</span>
        </div>
      </div>
    </SpecEntry>
  </section>

  <section id="motion" class="cat-section" data-nav>
    <header class="cat-section-head">
      <span class="cat-section-num">04</span>
      <div>
        <h2>Motion</h2>
        <p class="cat-section-lede">
          Motion explains a change, never decorates. Durations run 120 ms for a tonal response,
          180 ms by default and 260 ms for a larger surface.
        </p>
      </div>
    </header>

    <SpecEntry
      mark="04.1"
      title="Easing curves"
      note="One physical language: things settle on ease-out, leave on ease-in, and overshoot only on arrival."
    >
      <div class="cat-stage">
        <div class="cat-motion">
          <div v-for="curve in motionCurves" :key="curve.name" class="cat-motion-card">
            <svg viewBox="-4 -12 64 80" fill="none" aria-hidden="true">
              <path
                :d="curvePath(curve.points)"
                stroke="currentColor"
                stroke-width="2.5"
                stroke-linecap="round"
              />
            </svg>
            <p class="cat-motion-name">{{ curve.name }}</p>
            <p class="cat-motion-val">{{ curve.value }}</p>
            <p class="cat-motion-use">{{ curve.use }}</p>
          </div>
        </div>
      </div>
    </SpecEntry>
  </section>

  <section id="themes" class="cat-section" data-nav>
    <header class="cat-section-head">
      <span class="cat-section-num">05</span>
      <div>
        <h2>Themes</h2>
        <p class="cat-section-lede">
          Both readings ship in the stylesheet. With no theme pinned, light is the default and dark
          follows the operating system; a stored choice pins <code class="cat-inline-code">data-theme</code>.
        </p>
      </div>
    </header>

    <SpecEntry
      mark="05.1"
      title="Two readings of one ramp"
      note="Neither theme inverts the other: in light, a card is a step down in stock; in dark, a step up."
    >
      <div class="cat-theme-pair">
        <div class="cat-theme-card" data-theme="console-light">
          <p class="cat-theme-name">console-light</p>
          <div class="cat-theme-preview">
            <button type="button" class="btn btn-primary btn-xs">Primary</button>
            <span class="chip">Chip</span>
            <span class="note note-success">OK</span>
          </div>
          <p class="cat-theme-rule">
            Default for the sheet · <code>data-theme="console-light"</code>
          </p>
        </div>
        <div class="cat-theme-card" data-theme="console">
          <p class="cat-theme-name">console</p>
          <div class="cat-theme-preview">
            <button type="button" class="btn btn-primary btn-xs">Primary</button>
            <span class="chip">Chip</span>
            <span class="note note-success">OK</span>
          </div>
          <p class="cat-theme-rule">
            Follows <code>prefers-color-scheme: dark</code> · <code>data-theme="console"</code>
          </p>
        </div>
      </div>
    </SpecEntry>
  </section>
</template>
