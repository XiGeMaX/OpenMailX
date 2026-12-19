<script setup lang="ts">
import { computed, ref } from "vue";
import { useI18n } from "vue-i18n";
import {
  CalendarDays,
  CheckCircle2,
  CircleAlert,
  Copy,
  Download,
  FileText,
  Image as ImageIcon,
  ListChecks,
  LoaderCircle,
  RefreshCw,
  Sparkles,
} from "lucide-vue-next";
import ModalShell from "./ModalShell.vue";
import MotionTabSlider from "./MotionTabSlider.vue";
import { ApiError } from "../api";
import { runAIDailySummary } from "../ai";
import { addToast, errorMessage } from "../workspace";
import type { AIDailyVisualSummary } from "../types";

const { t, locale } = useI18n();
const emit = defineEmits<{ close: [] }>();
const format = ref<"text" | "visual">("text");
const loading = ref(false);
const error = ref("");
const textResult = ref("");
const visualResult = ref<AIDailyVisualSummary | null>(null);

const dateLabel = computed(() =>
  new Intl.DateTimeFormat(locale.value, {
    year: "numeric",
    month: "long",
    day: "numeric",
    weekday: "long",
  }).format(new Date()),
);
const hasCurrentResult = computed(() =>
  format.value === "visual" ? Boolean(visualResult.value) : Boolean(textResult.value),
);
const generateLabel = computed(() =>
  format.value === "visual" ? t("daily.generateVisual") : t("daily.generateText"),
);

function todayRange(): { since: string; until: string } {
  const now = new Date();
  const start = new Date(now.getFullYear(), now.getMonth(), now.getDate());
  const end = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1);
  return { since: start.toISOString(), until: end.toISOString() };
}

function dailyError(error: unknown): string {
  if (error instanceof ApiError) {
    if (error.code === "AI_NO_DAILY_MAIL") return t("daily.error.empty");
    if (error.code === "AI_INVALID_RESPONSE") return t("daily.error.invalidVisual");
    if (error.code === "AI_NOT_CONFIGURED" || error.code === "AI_FEATURE_DISABLED") {
      return t("daily.error.unavailable");
    }
  }
  return errorMessage(error);
}

async function generate(): Promise<void> {
  if (loading.value) return;
  const requestedFormat = format.value;
  const { since, until } = todayRange();
  loading.value = true;
  error.value = "";
  try {
    const result = await runAIDailySummary({
      format: requestedFormat,
      since,
      until,
      locale: locale.value,
      dateLabel: dateLabel.value,
    });
    if (requestedFormat === "visual") {
      const parsed = JSON.parse(result.content) as AIDailyVisualSummary;
      if (!parsed.title || !parsed.overview || !Array.isArray(parsed.highlights) || parsed.highlights.length === 0) {
        throw new Error("invalid visual summary");
      }
      visualResult.value = parsed;
    } else {
      textResult.value = result.content;
    }
  } catch (cause) {
    error.value = cause instanceof SyntaxError ? t("daily.error.invalidVisual") : dailyError(cause);
  } finally {
    loading.value = false;
  }
}

function selectFormat(next: "text" | "visual"): void {
  if (loading.value || format.value === next) return;
  format.value = next;
  error.value = "";
}

async function copySummary(): Promise<void> {
  if (!textResult.value) return;
  try {
    await navigator.clipboard.writeText(textResult.value);
    addToast(t("daily.toast.copied"), "success");
  } catch {
    addToast(t("daily.error.copy"), "danger");
  }
}

function roundedRect(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  width: number,
  height: number,
  radius: number,
): void {
  const r = Math.min(radius, width / 2, height / 2);
  ctx.beginPath();
  ctx.moveTo(x + r, y);
  ctx.lineTo(x + width - r, y);
  ctx.quadraticCurveTo(x + width, y, x + width, y + r);
  ctx.lineTo(x + width, y + height - r);
  ctx.quadraticCurveTo(x + width, y + height, x + width - r, y + height);
  ctx.lineTo(x + r, y + height);
  ctx.quadraticCurveTo(x, y + height, x, y + height - r);
  ctx.lineTo(x, y + r);
  ctx.quadraticCurveTo(x, y, x + r, y);
  ctx.closePath();
}

function breakToken(ctx: CanvasRenderingContext2D, token: string, maxWidth: number): string[] {
  const pieces: string[] = [];
  let current = "";
  for (const character of Array.from(token)) {
    const next = current + character;
    if (current && ctx.measureText(next).width > maxWidth) {
      pieces.push(current);
      current = character;
    } else {
      current = next;
    }
  }
  if (current) pieces.push(current);
  return pieces;
}

function wrapCanvasText(
  ctx: CanvasRenderingContext2D,
  value: string,
  maxWidth: number,
  maxLines: number,
): string[] {
  const lines: string[] = [];
  for (const paragraph of value.split(/\n+/)) {
    let line = "";
    const tokens = paragraph.trim().split(/\s+/).filter(Boolean);
    for (const token of tokens) {
      const candidate = line ? `${line} ${token}` : token;
      if (ctx.measureText(candidate).width <= maxWidth) {
        line = candidate;
        continue;
      }
      if (line) lines.push(line);
      line = "";
      if (ctx.measureText(token).width <= maxWidth) {
        line = token;
      } else {
        const pieces = breakToken(ctx, token, maxWidth);
        lines.push(...pieces.slice(0, -1));
        line = pieces[pieces.length - 1] ?? "";
      }
      if (lines.length >= maxLines) break;
    }
    if (line && lines.length < maxLines) lines.push(line);
    if (lines.length >= maxLines) break;
  }
  if (lines.length > maxLines) lines.length = maxLines;
  return lines.length ? lines : [""];
}

function ellipsize(ctx: CanvasRenderingContext2D, value: string, maxWidth: number): string {
  if (ctx.measureText(value).width <= maxWidth) return value;
  let result = value;
  while (result.length > 1 && ctx.measureText(`${result}…`).width > maxWidth) {
    result = result.slice(0, -1);
  }
  return `${result.trim()}…`;
}

function drawWrappedLines(
  ctx: CanvasRenderingContext2D,
  lines: string[],
  x: number,
  y: number,
  lineHeight: number,
  align: CanvasTextAlign,
): number {
  ctx.textAlign = align;
  for (let index = 0; index < lines.length; index += 1) {
    ctx.fillText(lines[index], x, y + index * lineHeight);
  }
  return y + lines.length * lineHeight;
}

function renderDigestImage(): Promise<Blob> {
  const summary = visualResult.value;
  if (!summary) return Promise.reject(new Error("No visual summary"));
  const canvas = document.createElement("canvas");
  canvas.width = 1200;
  canvas.height = 1500;
  const ctx = canvas.getContext("2d");
  if (!ctx) return Promise.reject(new Error("Canvas unavailable"));
  const rtl = locale.value === "ar-SA";
  const align: CanvasTextAlign = rtl ? "right" : "left";
  const anchorX = rtl ? 1112 : 88;
  const width = 1024;
  const sans = '"Inter", "SF Pro Display", "Segoe UI", "PingFang SC", sans-serif';

  ctx.fillStyle = "#f4f7fb";
  ctx.fillRect(0, 0, canvas.width, canvas.height);
  ctx.fillStyle = "#2563d9";
  ctx.fillRect(0, 0, 18, canvas.height);
  ctx.textBaseline = "top";

  ctx.font = `700 27px ${sans}`;
  ctx.fillStyle = "#2563d9";
  ctx.textAlign = "left";
  ctx.fillText("OpenMailX", 88, 78);
  ctx.font = `600 25px ${sans}`;
  ctx.fillStyle = "#66758a";
  ctx.textAlign = "right";
  ctx.fillText(summary.subtitle || dateLabel.value, 1112, 78);

  ctx.font = `750 68px ${sans}`;
  ctx.fillStyle = "#152235";
  const titleLines = wrapCanvasText(ctx, summary.title, width, 2);
  let cursor = drawWrappedLines(ctx, titleLines, anchorX, 154, 80, align);

  ctx.fillStyle = "#e2eaf8";
  ctx.fillRect(88, cursor + 22, width, 2);
  cursor += 48;
  ctx.font = `400 31px ${sans}`;
  ctx.fillStyle = "#33445a";
  const overviewLines = wrapCanvasText(ctx, summary.overview, width - 64, 3);
  const overviewHeight = overviewLines.length * 44 + 48;
  ctx.fillStyle = "#e7f0ff";
  roundedRect(ctx, 88, cursor, width, overviewHeight, 24);
  ctx.fill();
  ctx.fillStyle = "#2563d9";
  roundedRect(ctx, rtl ? 1082 : 88, cursor + 18, 7, overviewHeight - 36, 4);
  ctx.fill();
  ctx.fillStyle = "#263a54";
  drawWrappedLines(ctx, overviewLines, rtl ? 1058 : 126, cursor + 24, 44, align);
  cursor += overviewHeight + 48;

  const footerY = 1418;
  let actionsTop = footerY - 28;
  if (summary.actions.length) {
    const actionsHeight = 54 + summary.actions.length * 44;
    actionsTop = footerY - actionsHeight - 34;
    ctx.fillStyle = "#edf2f8";
    roundedRect(ctx, 88, actionsTop, width, actionsHeight, 22);
    ctx.fill();
    ctx.fillStyle = "#18745e";
    ctx.font = `700 24px ${sans}`;
    ctx.textAlign = align;
    ctx.fillText(t("daily.visual.actions"), anchorX, actionsTop + 20);
    let actionY = actionsTop + 68;
    for (const action of summary.actions) {
      ctx.fillStyle = "#18745e";
      ctx.beginPath();
      ctx.arc(rtl ? 1084 : 132, actionY + 14, 5, 0, Math.PI * 2);
      ctx.fill();
      ctx.fillStyle = "#203249";
      ctx.font = `600 25px ${sans}`;
      const meta = [action.when, action.owner].filter(Boolean).join(" · ");
      const metaWidth = meta ? Math.min(260, ctx.measureText(meta).width) : 0;
      const taskX = rtl ? 1068 : 152;
      const taskMax = width - 140 - (meta ? metaWidth + 26 : 0);
      ctx.textAlign = align;
      ctx.fillText(ellipsize(ctx, action.task, taskMax), taskX, actionY);
      if (meta) {
        ctx.font = `500 22px ${sans}`;
        ctx.fillStyle = "#66758a";
        ctx.textAlign = rtl ? "left" : "right";
        ctx.fillText(ellipsize(ctx, meta, 260), rtl ? 112 : 1112, actionY + 2);
      }
      actionY += 44;
    }
  }

  const closingTop = summary.closing ? actionsTop - 58 : actionsTop;
  const highlightsTop = cursor;
  const highlightsBottom = closingTop - 30;
  const available = Math.max(110, highlightsBottom - highlightsTop);
  const perHighlight = available / Math.max(1, summary.highlights.length);
  const textLineHeight = perHighlight >= 102 ? 34 : 30;
  const maxHighlightLines = Math.max(1, Math.min(2, Math.floor((perHighlight - 46) / textLineHeight)));
  let highlightY = highlightsTop;
  for (const highlight of summary.highlights) {
    ctx.fillStyle = "#2563d9";
    ctx.font = `700 21px ${sans}`;
    ctx.textAlign = align;
    ctx.fillText(ellipsize(ctx, highlight.label, width), anchorX, highlightY);
    highlightY += 29;
    ctx.fillStyle = "#18283d";
    ctx.font = `500 29px ${sans}`;
    const lines = wrapCanvasText(ctx, highlight.text, width, maxHighlightLines);
    highlightY = drawWrappedLines(ctx, lines, anchorX, highlightY, textLineHeight, align) + 17;
  }

  if (summary.closing) {
    ctx.fillStyle = "#66758a";
    ctx.font = `500 24px ${sans}`;
    ctx.textAlign = align;
    ctx.fillText(ellipsize(ctx, summary.closing, width), anchorX, closingTop);
  }
  ctx.fillStyle = "#cfd8e6";
  ctx.fillRect(88, footerY + 22, width, 2);
  ctx.font = `600 20px ${sans}`;
  ctx.fillStyle = "#7a8798";
  ctx.textAlign = align;
  ctx.fillText(t("daily.visual.footer"), anchorX, footerY + 42);

  return new Promise((resolve, reject) => {
    canvas.toBlob((blob) => {
      if (blob) resolve(blob);
      else reject(new Error("Image export failed"));
    }, "image/png");
  });
}

async function downloadImage(): Promise<void> {
  if (!visualResult.value) return;
  try {
    const blob = await renderDigestImage();
    const url = URL.createObjectURL(blob);
    const link = document.createElement("a");
    const stamp = new Date().toISOString().slice(0, 10);
    link.href = url;
    link.download = `openmailx-daily-${stamp}.png`;
    document.body.appendChild(link);
    link.click();
    link.remove();
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
    addToast(t("daily.toast.downloaded"), "success");
  } catch {
    addToast(t("daily.error.download"), "danger");
  }
}
</script>

<template>
  <ModalShell
    :title="t('daily.title')"
    :eyebrow="t('daily.eyebrow')"
    size="large"
    @close="emit('close')"
  >
    <div class="daily-digest">
      <header class="daily-digest__controls">
        <div>
          <span class="daily-digest__date"><CalendarDays :size="15" /> {{ dateLabel }}</span>
          <p>{{ t("daily.subtitle") }}</p>
        </div>
        <div class="daily-digest__formats motion-choice" role="radiogroup" :aria-label="t('daily.formatLabel')">
          <button
            type="button"
            role="radio"
            :aria-checked="format === 'text'"
            :class="{ 'is-active': format === 'text' }"
            @click="selectFormat('text')"
          >
            <FileText :size="15" />
            {{ t("daily.formatText") }}
            <MotionTabSlider :active="format === 'text'" layout-id="daily-format-slider" border-radius="var(--radius-sm)" />
          </button>
          <button
            type="button"
            role="radio"
            :aria-checked="format === 'visual'"
            :class="{ 'is-active': format === 'visual' }"
            @click="selectFormat('visual')"
          >
            <ImageIcon :size="15" />
            {{ t("daily.formatVisual") }}
            <MotionTabSlider :active="format === 'visual'" layout-id="daily-format-slider" border-radius="var(--radius-sm)" />
          </button>
        </div>
      </header>

      <div v-if="loading" class="daily-digest__loading" role="status" :aria-label="t('daily.generating')">
        <span><Sparkles :size="18" /></span>
        <div><i></i><i></i><i></i></div>
        <p>{{ t("daily.generating") }}</p>
      </div>

      <div v-else-if="error" class="daily-digest__error" role="alert">
        <span><CircleAlert :size="20" /></span>
        <div>
          <strong>{{ t("daily.errorTitle") }}</strong>
          <p>{{ error }}</p>
        </div>
        <button class="button button--soft button--compact" type="button" @click="generate">
          <RefreshCw :size="15" /> {{ t("daily.retry") }}
        </button>
      </div>

      <template v-else-if="hasCurrentResult">
        <article v-if="format === 'text' && textResult" class="daily-digest__text">
          <header>
            <span><Sparkles :size="15" /> {{ t("daily.text.resultLabel") }}</span>
          </header>
          <p>{{ textResult }}</p>
        </article>

        <article v-else-if="format === 'visual' && visualResult" class="daily-digest__visual">
          <div class="daily-visual-card">
            <header>
              <span>OpenMailX</span>
              <small>{{ visualResult.subtitle || dateLabel }}</small>
            </header>
            <h3>{{ visualResult.title }}</h3>
            <p class="daily-visual-card__overview">{{ visualResult.overview }}</p>
            <section>
              <span v-for="highlight in visualResult.highlights" :key="`${highlight.label}-${highlight.text}`">
                <strong>{{ highlight.label }}</strong>
                <p>{{ highlight.text }}</p>
              </span>
            </section>
            <section v-if="visualResult.actions.length" class="daily-visual-card__actions">
              <h4><ListChecks :size="14" /> {{ t("daily.visual.actions") }}</h4>
              <div v-for="action in visualResult.actions" :key="`${action.task}-${action.when}`">
                <CheckCircle2 :size="14" />
                <span>{{ action.task }}</span>
                <small>{{ [action.when, action.owner].filter(Boolean).join(" · ") }}</small>
              </div>
            </section>
            <footer>
              <p v-if="visualResult.closing">{{ visualResult.closing }}</p>
              <small>OpenMailX · {{ t("daily.visual.footer") }}</small>
            </footer>
          </div>
        </article>
      </template>

      <div v-else class="daily-digest__empty">
        <span><Sparkles :size="23" /></span>
        <h3>{{ format === "visual" ? t("daily.emptyVisualTitle") : t("daily.emptyTextTitle") }}</h3>
        <p>{{ format === "visual" ? t("daily.emptyVisualBody") : t("daily.emptyTextBody") }}</p>
        <button class="button button--primary" type="button" @click="generate">
          <Sparkles :size="16" /> {{ generateLabel }}
        </button>
      </div>
    </div>

    <template #footer>
      <div class="daily-digest__footer">
        <button class="button button--ghost" type="button" :disabled="loading" @click="emit('close')">
          {{ t("actions.close") }}
        </button>
        <div>
          <button
            v-if="hasCurrentResult"
            class="button button--soft"
            type="button"
            :disabled="loading"
            @click="generate"
          >
            <RefreshCw :size="15" /> {{ t("daily.regenerate") }}
          </button>
          <button
            v-if="format === 'visual' && visualResult"
            class="button button--primary"
            type="button"
            :disabled="loading"
            @click="downloadImage"
          >
            <Download :size="15" /> {{ t("daily.download") }}
          </button>
          <button
            v-else-if="format === 'text' && textResult"
            class="button button--primary"
            type="button"
            @click="copySummary"
          >
            <Copy :size="15" /> {{ t("daily.copy") }}
          </button>
        </div>
      </div>
    </template>
  </ModalShell>
</template>
