<template>
  <AuthLayout>
    <section class="space-y-5" :aria-busy="submitting">
      <h1 class="text-xl font-semibold text-gray-900 dark:text-white">
        {{ t('auth.desktopAuthorizationTitle') }}
      </h1>
      <template v-if="authorization && authStore.user">
        <p class="text-sm text-gray-600 dark:text-gray-300">
          {{ t('auth.desktopAuthorizationAccount', { email: authStore.user.email }) }}
        </p>
        <p class="text-sm text-gray-600 dark:text-gray-300">
          {{ t('auth.desktopAuthorizationHint') }}
        </p>
        <p v-if="error" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ error }}</p>
        <div class="flex justify-end gap-3">
          <button type="button" class="btn btn-secondary" :disabled="submitting" @click="deny">
            {{ t('common.cancel') }}
          </button>
          <button type="button" class="btn btn-primary" :disabled="submitting" @click="approve">
            {{ t('auth.desktopAuthorizationApprove') }}
          </button>
        </div>
      </template>
      <p v-else role="alert" class="text-sm text-red-600 dark:text-red-400">
        {{ t('auth.desktopAuthorizationInvalid') }}
      </p>
    </section>
  </AuthLayout>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { apiClient } from '@/api/client'
import { AuthLayout } from '@/components/layout'
import { useAuthStore } from '@/stores/auth'
import { desktopAuthorizationResultURL, parseDesktopAuthorizationQuery } from '@/utils/desktopAuthCallback'

const route = useRoute()
const authStore = useAuthStore()
const { t } = useI18n()
const authorization = computed(() => parseDesktopAuthorizationQuery(route.query))
const submitting = ref(false)
const error = ref('')

async function approve(): Promise<void> {
  const request = authorization.value
  const userID = authStore.user?.id
  if (!request || userID === undefined || submitting.value) return
  const originalPath = route.fullPath
  submitting.value = true
  error.value = ''
  try {
    const { data } = await apiClient.post<{ code: string }>('/auth/desktop/authorize', {
      user_id: userID,
      redirect_uri: request.redirect_uri,
      code_challenge: request.code_challenge,
      code_challenge_method: request.code_challenge_method
    })
    if (route.fullPath !== originalPath) return
    if (authStore.user?.id === userID) {
      window.location.replace(desktopAuthorizationResultURL(request, data.code))
    } else {
      error.value = t('auth.desktopAuthorizationFailed')
    }
  } catch {
    error.value = t('auth.desktopAuthorizationFailed')
  } finally {
    submitting.value = false
  }
}

function deny(): void {
  const request = authorization.value
  if (request && !submitting.value) window.location.replace(desktopAuthorizationResultURL(request))
}
</script>
