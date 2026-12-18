<script setup lang="ts">
import { computed, reactive, ref } from "vue";
import { useI18n } from "vue-i18n";
import {
  BriefcaseBusiness,
  Building2,
  ChevronRight,
  Mail,
  Phone,
  Plus,
  Search,
  Send,
  Tag,
  UserPlus,
} from "lucide-vue-next";
import ModalShell from "./ModalShell.vue";
import { api } from "../api";
import { addToast, errorMessage, state } from "../workspace";
import { avatarTone, initials } from "../format";
import type { AddressBook, Contact } from "../types";

const { t } = useI18n();
const emit = defineEmits<{ compose: [payload: { to: string; subject: string; body: string }] }>();
const query = ref("");
const selectedId = ref(state.contacts[0]?.id ?? "");
const editorOpen = ref(false);
const editingId = ref("");
const addressBooks = ref<AddressBook[]>([]);
const saving = ref(false);
const formError = ref("");
const form = reactive({
  addressBookId: "",
  name: "",
  email: "",
  phone: "",
  company: "",
  tags: "",
});

const filtered = computed(() => {
  const needle = query.value.trim().toLowerCase();
  if (!needle) return state.contacts;
  return state.contacts.filter((contact) => [contact.name, contact.email, contact.company ?? "", ...(contact.tags ?? [])].some((value) => value.toLowerCase().includes(needle)));
});
const selected = computed(() => state.contacts.find((contact) => contact.id === selectedId.value) ?? filtered.value[0]);
const accountName = computed(() => new Map(state.accounts.map((account) => [account.id, account.name])));

async function openEditor(contact?: Contact): Promise<void> {
  formError.value = "";
  editingId.value = contact?.id ?? "";
  if (contact) {
    form.addressBookId = contact.addressBookId;
    form.name = contact.name;
    form.email = contact.email;
    form.phone = contact.phone ?? "";
    form.company = contact.company ?? "";
    form.tags = (contact.tags ?? []).join(", ");
  } else {
    if (!addressBooks.value.length) {
      addressBooks.value = (await api.get<{ items: AddressBook[] }>("/api/v1/address-books")).items;
    }
    form.addressBookId = addressBooks.value[0]?.id ?? "";
    form.name = "";
    form.email = "";
    form.phone = "";
    form.company = "";
    form.tags = "";
  }
  editorOpen.value = true;
}

async function saveContact(): Promise<void> {
  formError.value = "";
  if (!form.name.trim() || !form.email.trim()) {
    formError.value = t("contacts.validation.required");
    return;
  }
  saving.value = true;
  try {
    const tags = form.tags.split(/[,;]+/).map((item) => item.trim()).filter(Boolean);
    let contact: Contact;
    if (editingId.value) {
      contact = await api.patch<Contact>(`/api/v1/contacts/${editingId.value}`, {
        name: form.name.trim(),
        email: form.email.trim(),
        phone: form.phone.trim(),
        company: form.company.trim(),
        tags,
      });
      const index = state.contacts.findIndex((item) => item.id === contact.id);
      if (index >= 0) state.contacts[index] = contact;
    } else {
      if (!form.addressBookId) {
        addressBooks.value = (await api.get<{ items: AddressBook[] }>("/api/v1/address-books")).items;
        form.addressBookId = addressBooks.value[0]?.id ?? "";
      }
      contact = await api.post<Contact>("/api/v1/contacts", {
        addressBookId: form.addressBookId,
        name: form.name.trim(),
        email: form.email.trim(),
        phone: form.phone.trim(),
        company: form.company.trim(),
        tags,
      });
      state.contacts = [...state.contacts, contact].sort((a, b) => a.name.localeCompare(b.name));
    }
    selectedId.value = contact.id;
    editorOpen.value = false;
    addToast(editingId.value ? t("contacts.toast.updated") : t("contacts.toast.added"), "success");
  } catch (error) {
    formError.value = errorMessage(error);
  } finally {
    saving.value = false;
  }
}

function writeTo(contact: Contact): void {
  emit("compose", { to: contact.email, subject: "", body: "" });
}
</script>

<template>
  <div class="module-view contacts-view">
    <header class="module-header">
      <div>
        <p class="eyebrow">{{ t("contacts.eyebrow") }}</p>
        <h1>{{ t("contacts.title") }}</h1>
      </div>
      <button class="button button--primary button--compact" type="button" @click="openEditor()">
        <UserPlus :size="16" /> {{ t("contacts.new") }}
      </button>
    </header>
    <div class="contacts-layout">
      <section class="contacts-index">
        <div class="search-shell search-shell--full">
          <Search :size="17" />
          <input v-model="query" type="search" :placeholder="t('contacts.searchPlaceholder')" :aria-label="t('contacts.searchLabel')" />
        </div>
        <div class="contacts-index__meta"><span>{{ t("contacts.count", { count: filtered.length }) }}</span><span>{{ t("contacts.sortedByName") }}</span></div>
        <div class="contact-list">
          <button
            v-for="contact in filtered"
            :key="contact.id"
            class="contact-row"
            :class="{ 'is-active': selected?.id === contact.id }"
            type="button"
            @click="selectedId = contact.id"
          >
            <span class="contact-avatar" :class="`avatar-tone--${avatarTone(contact.name)}`">{{ initials(contact.name) }}</span>
            <span class="contact-row__copy">
              <strong>{{ contact.name }}</strong>
              <small>{{ contact.company || contact.email }}</small>
            </span>
            <ChevronRight class="directional-icon" :size="15" />
          </button>
          <div v-if="!filtered.length" class="module-empty module-empty--small">
            <Search :size="23" /><h3>{{ t("contacts.emptySearchTitle") }}</h3><p>{{ t("contacts.emptySearchBody") }}</p>
          </div>
        </div>
      </section>

      <section v-if="selected" class="contact-detail">
        <div class="contact-hero">
          <span class="contact-avatar contact-avatar--hero" :class="`avatar-tone--${avatarTone(selected.name)}`">{{ initials(selected.name) }}</span>
          <div class="contact-hero__copy">
            <p class="eyebrow">{{ selected.tags?.[0] || t("contacts.contact") }}</p>
            <h2>{{ selected.name }}</h2>
            <p>{{ selected.company || t("contacts.personalContact") }} · {{ accountName.get(selected.accountId) || t("contacts.local") }}</p>
          </div>
          <div class="contact-hero__actions">
            <button class="button button--primary button--compact" type="button" @click="writeTo(selected)"><Send :size="15" /> {{ t("contacts.sendEmail") }}</button>
            <button class="button button--quiet button--compact" type="button" @click="openEditor(selected)">{{ t("actions.edit") }}</button>
          </div>
        </div>

        <div class="contact-details-grid">
          <article class="detail-tile detail-tile--wide">
            <span class="detail-tile__icon detail-tile__icon--blue"><Mail :size="18" /></span>
            <div><small>{{ t("contacts.fields.email") }}</small><strong>{{ selected.email }}</strong></div>
            <button type="button" @click="writeTo(selected)">{{ t("actions.compose") }}</button>
          </article>
          <article class="detail-tile">
            <span class="detail-tile__icon detail-tile__icon--amber"><Phone :size="18" /></span>
            <div><small>{{ t("contacts.fields.phone") }}</small><strong>{{ selected.phone || t("contacts.notAdded") }}</strong></div>
          </article>
          <article class="detail-tile">
            <span class="detail-tile__icon detail-tile__icon--green"><Building2 :size="18" /></span>
            <div><small>{{ t("contacts.fields.company") }}</small><strong>{{ selected.company || t("contacts.notAdded") }}</strong></div>
          </article>
          <article class="detail-tile detail-tile--wide">
            <span class="detail-tile__icon detail-tile__icon--violet"><Tag :size="18" /></span>
            <div><small>{{ t("contacts.fields.tags") }}</small><strong>{{ selected.tags?.length ? selected.tags.join(" · ") : t("contacts.notAdded") }}</strong></div>
          </article>
        </div>
        <div class="contact-note">
          <p class="eyebrow">{{ t("contacts.notes") }}</p>
          <p>{{ selected.notes || t("contacts.noNotes") }}</p>
        </div>
      </section>
      <section v-else class="contact-detail contact-detail--empty">
        <span class="contact-empty-art"><BriefcaseBusiness :size="28" /></span>
        <h2>{{ t("contacts.emptyTitle") }}</h2>
        <p>{{ t("contacts.emptyBody") }}</p>
        <button class="button button--primary" type="button" @click="openEditor()"><Plus :size="16" /> {{ t("contacts.new") }}</button>
      </section>
    </div>

    <ModalShell v-if="editorOpen" :title="editingId ? t('contacts.edit') : t('contacts.new')" :eyebrow="t('contacts.dialog.eyebrow')" @close="editorOpen = false">
      <form class="stack-form" @submit.prevent="saveContact">
        <div class="form-grid">
          <label class="field"><span>{{ t("contacts.fields.name") }}</span><input v-model="form.name" autofocus autocomplete="name" :placeholder="t('contacts.placeholders.name')" /></label>
          <label class="field"><span>{{ t("contacts.fields.email") }}</span><input v-model="form.email" type="email" autocomplete="email" :placeholder="t('contacts.placeholders.email')" /></label>
        </div>
        <div class="form-grid">
          <label class="field"><span>{{ t("contacts.fields.company") }}</span><input v-model="form.company" autocomplete="organization" :placeholder="t('contacts.placeholders.company')" /></label>
          <label class="field"><span>{{ t("contacts.fields.phone") }}</span><input v-model="form.phone" type="tel" autocomplete="tel" :placeholder="t('contacts.placeholders.phone')" /></label>
        </div>
        <label class="field"><span>{{ t("contacts.fields.tags") }}</span><input v-model="form.tags" :placeholder="t('contacts.placeholders.tags')" /></label>
        <p v-if="formError" class="form-error" role="alert">{{ formError }}</p>
        <div class="dialog-actions">
          <button class="button button--ghost" type="button" @click="editorOpen = false">{{ t("actions.cancel") }}</button>
          <button class="button button--primary" type="submit" :disabled="saving">{{ saving ? t("common.saving") : editingId ? t("actions.saveChanges") : t("contacts.add") }}</button>
        </div>
      </form>
    </ModalShell>
  </div>
</template>
