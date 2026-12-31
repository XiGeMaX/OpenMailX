<script setup lang="ts">
import { computed } from "vue";
import { avatarImageSource, avatarPresetIcon } from "../avatars";

const props = defineProps<{
  name: string;
  avatar?: string;
  admin?: boolean;
}>();

const image = computed(() => avatarImageSource(props.avatar));
const icon = computed(() => avatarPresetIcon(props.avatar));
const initial = computed(() => (props.name.trim().slice(0, 1) || "?").toUpperCase());
</script>

<template>
  <span
    class="member-avatar"
    :class="{ 'member-avatar--admin': admin, 'member-avatar--image': Boolean(image) }"
  >
    <img v-if="image" :src="image" alt="" />
    <component :is="icon" v-else-if="icon" :size="18" />
    <template v-else>{{ initial }}</template>
  </span>
</template>
