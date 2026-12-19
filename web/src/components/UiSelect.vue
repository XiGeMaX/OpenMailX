<script setup lang="ts" generic="T extends string | number">
import {
  computed,
  nextTick,
  onBeforeUnmount,
  ref,
  watch,
} from "vue";
import { Check, ChevronDown } from "lucide-vue-next";
import { useI18n } from "vue-i18n";
import { positionAnchoredPanel } from "../useAnchoredPanel";

interface SelectOption {
  value: T;
  label: string;
  description?: string;
  disabled?: boolean;
}

const props = withDefaults(
  defineProps<{
    modelValue: T;
    options: SelectOption[];
    disabled?: boolean;
    placeholder?: string;
    ariaLabel?: string;
    labelledby?: string;
    triggerLabel?: string;
  }>(),
  {
    disabled: false,
    placeholder: "",
    ariaLabel: "",
    labelledby: "",
    triggerLabel: "",
  },
);
const emit = defineEmits<{
  "update:modelValue": [value: T];
  change: [value: T];
}>();
const { t } = useI18n();
const trigger = ref<HTMLButtonElement>();
const panel = ref<HTMLElement>();
const open = ref(false);
const activeIndex = ref(-1);
const panelStyle = ref<Record<string, string>>({});
const menuId = `ui-select-${Math.random().toString(36).slice(2, 9)}`;
let typeahead = "";
let typeaheadTimer: number | undefined;
let viewportListening = false;

const selectedIndex = computed(() =>
  props.options.findIndex((option) => option.value === props.modelValue),
);
const selectedOption = computed(() =>
  selectedIndex.value >= 0 ? props.options[selectedIndex.value] : undefined,
);
const displayLabel = computed(
  () =>
    props.triggerLabel ||
    selectedOption.value?.label ||
    props.placeholder ||
    t("controls.select.placeholder"),
);

function enabledIndex(start: number, direction: 1 | -1): number {
  const total = props.options.length;
  if (!total) return -1;
  for (let offset = 0; offset < total; offset += 1) {
    const index = (start + offset * direction + total * total) % total;
    if (!props.options[index]?.disabled) return index;
  }
  return -1;
}

function reposition(): void {
  panelStyle.value = positionAnchoredPanel(trigger.value, {
    minWidth: 220,
    maxWidth: 520,
    maxHeight: 360,
    preferredHeight: Math.min(360, props.options.length * 44 + 16),
  }) as Record<string, string>;
}

function scrollActiveIntoView(): void {
  void nextTick(() => {
    panel.value
      ?.querySelector<HTMLElement>(
        `[data-option-index="${activeIndex.value}"]`,
      )
      ?.scrollIntoView({ block: "nearest" });
  });
}

function openMenu(startAt?: number): void {
  if (props.disabled || open.value || !props.options.length) return;
  open.value = true;
  const selected = selectedIndex.value;
  const requested = startAt ?? (selected >= 0 && !props.options[selected]?.disabled ? selected : 0);
  activeIndex.value =
    !props.options[requested]?.disabled
      ? requested
      : enabledIndex(requested, 1);
  if (activeIndex.value < 0) activeIndex.value = enabledIndex(0, 1);
  void nextTick(() => {
    reposition();
    scrollActiveIntoView();
  });
}

function closeMenu(restoreFocus = true): void {
  if (!open.value) return;
  open.value = false;
  if (restoreFocus) {
    void nextTick(() => trigger.value?.focus({ preventScroll: true }));
  }
}

function choose(option: SelectOption): void {
  if (option.disabled) return;
  const changed = option.value !== props.modelValue;
  emit("update:modelValue", option.value);
  if (changed) emit("change", option.value);
  closeMenu();
}

function moveActive(direction: 1 | -1, edge?: "start" | "end"): void {
  if (!props.options.length) return;
  if (edge === "start") {
    activeIndex.value = enabledIndex(0, 1);
  } else if (edge === "end") {
    activeIndex.value = enabledIndex(props.options.length - 1, -1);
    if (activeIndex.value < 0) activeIndex.value = enabledIndex(0, 1);
  } else {
    const current = activeIndex.value < 0 ? selectedIndex.value : activeIndex.value;
    activeIndex.value = enabledIndex(current + direction, direction);
  }
  scrollActiveIntoView();
}

function runTypeahead(key: string): void {
  window.clearTimeout(typeaheadTimer);
  typeahead = `${typeahead}${key}`.toLocaleLowerCase();
  const match = props.options.findIndex(
    (option) =>
      !option.disabled &&
      option.label.toLocaleLowerCase().startsWith(typeahead),
  );
  if (match >= 0 && open.value) {
    activeIndex.value = match;
    scrollActiveIntoView();
  }
  typeaheadTimer = window.setTimeout(() => {
    typeahead = "";
  }, 650);
}

function onTriggerKeydown(event: KeyboardEvent): void {
  if (props.disabled) return;
  if (event.key === "Escape" && open.value) {
    event.preventDefault();
    event.stopPropagation();
    closeMenu();
    return;
  }
  if (event.key === "Tab") {
    closeMenu(false);
    return;
  }
  if (event.key === "ArrowDown" || event.key === "ArrowUp") {
    event.preventDefault();
    event.stopPropagation();
    if (!open.value) openMenu();
    else moveActive(event.key === "ArrowDown" ? 1 : -1);
    return;
  }
  if (event.key === "Home" || event.key === "End") {
    if (!open.value) return;
    event.preventDefault();
    moveActive(1, event.key === "Home" ? "start" : "end");
    return;
  }
  if (event.key === "Enter" || event.key === " ") {
    event.preventDefault();
    event.stopPropagation();
    if (!open.value) openMenu();
    else if (activeIndex.value >= 0) choose(props.options[activeIndex.value]);
    return;
  }
  if (
    event.key.length === 1 &&
    !event.ctrlKey &&
    !event.metaKey &&
    !event.altKey
  ) {
    event.preventDefault();
    event.stopPropagation();
    if (!open.value) openMenu();
    runTypeahead(event.key);
  }
}

function onDocumentPointerDown(event: PointerEvent): void {
  const target = event.target as Node | null;
  if (
    target &&
    !trigger.value?.contains(target) &&
    !panel.value?.contains(target)
  ) {
    closeMenu(false);
  }
}

function onViewportChange(): void {
  if (open.value) reposition();
}

function removeViewportListeners(): void {
  if (!viewportListening) return;
  window.removeEventListener("resize", onViewportChange);
  window.removeEventListener("scroll", onViewportChange, true);
  window.visualViewport?.removeEventListener("resize", onViewportChange);
  window.visualViewport?.removeEventListener("scroll", onViewportChange);
  document.removeEventListener("pointerdown", onDocumentPointerDown);
  viewportListening = false;
}

watch(open, (isOpen) => {
  if (isOpen && !viewportListening) {
    window.addEventListener("resize", onViewportChange, { passive: true });
    window.addEventListener("scroll", onViewportChange, {
      capture: true,
      passive: true,
    });
    window.visualViewport?.addEventListener("resize", onViewportChange, { passive: true });
    window.visualViewport?.addEventListener("scroll", onViewportChange, { passive: true });
    document.addEventListener("pointerdown", onDocumentPointerDown);
    viewportListening = true;
  } else if (!isOpen) {
    removeViewportListeners();
  }
});

watch(
  () => props.options,
  () => {
    if (open.value && activeIndex.value >= props.options.length) {
      activeIndex.value = enabledIndex(0, 1);
    }
  },
  { deep: true },
);

onBeforeUnmount(() => {
  removeViewportListeners();
  window.clearTimeout(typeaheadTimer);
});
</script>

<template>
  <div class="ui-select" :class="{ 'is-open': open, 'is-disabled': props.disabled }">
    <button
      ref="trigger"
      class="ui-select__trigger"
      type="button"
      role="combobox"
      aria-haspopup="listbox"
      :aria-expanded="open"
      :aria-controls="menuId"
      :aria-label="props.ariaLabel || undefined"
      :aria-labelledby="props.labelledby || undefined"
      :aria-activedescendant="open && activeIndex >= 0 ? `${menuId}-option-${activeIndex}` : undefined"
      :disabled="props.disabled"
      @click="open ? closeMenu() : openMenu()"
      @keydown="onTriggerKeydown"
    >
      <span class="ui-select__value"><bdi>{{ displayLabel }}</bdi></span>
      <ChevronDown class="ui-select__chevron" :size="15" aria-hidden="true" />
    </button>

    <Teleport to="body">
      <Transition name="ui-popover">
        <div
          v-if="open"
          :id="menuId"
          ref="panel"
          class="ui-popover-layer ui-select__panel"
          :style="panelStyle"
          role="listbox"
          :aria-label="props.ariaLabel || t('controls.select.label')"
        >
          <div class="ui-select__list">
            <button
              v-for="(option, index) in props.options"
              :id="`${menuId}-option-${index}`"
              :key="String(option.value)"
              class="ui-select__option"
              :class="{
                'is-active': activeIndex === index,
                'is-selected': option.value === props.modelValue,
              }"
              type="button"
              role="option"
              :aria-selected="option.value === props.modelValue"
              :disabled="option.disabled"
              :data-option-index="index"
              tabindex="-1"
              @pointerenter="!option.disabled && (activeIndex = index)"
              @click="choose(option)"
            >
              <span class="ui-select__option-copy">
                <span class="ui-select__option-label"><bdi>{{ option.label }}</bdi></span>
                <small v-if="option.description"><span><bdi>{{ option.description }}</bdi></span></small>
              </span>
              <Check
                v-if="option.value === props.modelValue"
                class="ui-select__check"
                :size="15"
                aria-hidden="true"
              />
            </button>
          </div>
        </div>
      </Transition>
    </Teleport>
  </div>
</template>
