<script lang="ts">
  import { Key } from 'lucide-svelte'
  import { api } from '../../api/client'
  import Card from '../../lib/ui/Card.svelte'

  interface Props {
    authMode: 'password' | 'oidc' | 'saml'
    oidcIssuerUrl: string
    oidcClientId: string
    oidcClientSecret: string
    oidcScopes: string
    samlEntryPoint: string
    samlIssuer: string
    samlCert: string
  }

  let {
    authMode = $bindable(),
    oidcIssuerUrl = $bindable(),
    oidcClientId = $bindable(),
    oidcClientSecret = $bindable(),
    oidcScopes = $bindable(),
    samlEntryPoint = $bindable(),
    samlIssuer = $bindable(),
    samlCert = $bindable(),
  }: Props = $props()

  let ssoTesting = $state(false)
  let ssoTestState = $state<'idle' | 'ok' | 'error'>('idle')
  let ssoTestMessage = $state('')

  let ssoTestKey = $derived(
    JSON.stringify([
      authMode,
      oidcIssuerUrl,
      oidcClientId,
      oidcClientSecret,
      oidcScopes,
      samlEntryPoint,
      samlIssuer,
      samlCert,
    ]),
  )
  $effect(() => {
    void ssoTestKey
    ssoTestState = 'idle'
    ssoTestMessage = ''
  })

  async function testConnection() {
    if (ssoTesting) return
    ssoTesting = true
    ssoTestState = 'idle'
    ssoTestMessage = ''
    try {
      if (authMode === 'oidc') {
        const res = await api.testOidcConnection({
          issuerUrl: oidcIssuerUrl.trim(),
          clientId: oidcClientId.trim(),
          scopes: oidcScopes.trim(),
          clientSecret: oidcClientSecret,
        })
        if (res.ok === false || res.error) {
          ssoTestState = 'error'
          ssoTestMessage = res.error || res.message || 'OIDC connection test failed'
        } else {
          ssoTestState = 'ok'
          ssoTestMessage = res.message || 'OIDC connection test passed. You can save settings now.'
        }
      } else {
        const res = await api.testSamlConnection({
          samlEntryPoint: samlEntryPoint.trim(),
          samlIssuer: samlIssuer.trim(),
          samlCert,
        })
        if (res.ok === false || res.error) {
          ssoTestState = 'error'
          ssoTestMessage = res.error || res.message || 'SAML connection test failed'
        } else {
          ssoTestState = 'ok'
          ssoTestMessage = res.message || 'SAML configuration verified. You can save settings now.'
        }
      }
    } catch (err) {
      ssoTestState = 'error'
      ssoTestMessage = err instanceof Error ? err.message : String(err)
    } finally {
      ssoTesting = false
    }
  }
</script>

    <!-- SECTION 3: Single Sign-On (SSO) -->
    <Card padding="md" class="space-y-4">
      <div class="flex items-center justify-between pb-2 border-b border-border">
        <div class="flex items-center gap-2">
          <Key class="w-4 h-4 text-brand-500" />
          <h2 class="text-sm font-bold text-text-main">Single Sign-On (SSO)</h2>
        </div>
      </div>

      <div class="space-y-3 text-xs">
        <div class="space-y-1">
          <label for="auth-mode-select" class="block font-semibold text-text-main">Authentication Mode</label>
          <select
            id="auth-mode-select"
            bind:value={authMode}
            class="w-full px-3 py-2 rounded-lg bg-bg border border-border text-xs text-text-main focus:outline-none focus:border-brand-500"
          >
            <option value="password">Password Only</option>
            <option value="oidc">OpenID Connect (OIDC)</option>
            <option value="saml">SAML 2.0 SSO</option>
          </select>
        </div>

        {#if authMode === 'oidc'}
          <div class="space-y-2 pt-2 border-t border-border/60">
            <div class="space-y-1">
              <label for="oidc-issuer" class="block font-semibold text-text-muted">Issuer URL</label>
              <input
                id="oidc-issuer"
                type="text"
                bind:value={oidcIssuerUrl}
                placeholder="https://accounts.google.com or Okta URL"
                class="w-full px-3 py-1.5 rounded-lg bg-bg border border-border text-xs font-mono text-text-main"
              />
            </div>
            <div class="space-y-1">
              <label for="oidc-client-id" class="block font-semibold text-text-muted">Client ID</label>
              <input
                id="oidc-client-id"
                type="text"
                bind:value={oidcClientId}
                placeholder="client-id"
                class="w-full px-3 py-1.5 rounded-lg bg-bg border border-border text-xs font-mono text-text-main"
              />
            </div>
            <div class="space-y-1">
              <label for="oidc-client-secret" class="block font-semibold text-text-muted">Client Secret</label>
              <input
                id="oidc-client-secret"
                type="password"
                autocomplete="new-password"
                bind:value={oidcClientSecret}
                placeholder="Leave blank to keep the saved secret"
                class="w-full px-3 py-1.5 rounded-lg bg-bg border border-border text-xs font-mono text-text-main"
              />
              <p class="text-text-subtle">Required for confidential clients. The saved secret is never shown; leave this blank to keep it, or type a new value to replace it.</p>
            </div>
            <div class="space-y-1">
              <label for="oidc-scopes" class="block font-semibold text-text-muted">Scopes</label>
              <input
                id="oidc-scopes"
                type="text"
                bind:value={oidcScopes}
                placeholder="openid profile email"
                class="w-full px-3 py-1.5 rounded-lg bg-bg border border-border text-xs font-mono text-text-main"
              />
            </div>
          </div>
        {:else if authMode === 'saml'}
          <div class="space-y-2 pt-2 border-t border-border/60">
            <div class="space-y-1">
              <label for="saml-entrypoint" class="block font-semibold text-text-muted">SAML EntryPoint (SSO URL)</label>
              <input
                id="saml-entrypoint"
                type="text"
                bind:value={samlEntryPoint}
                placeholder="https://idp.example.com/sso"
                class="w-full px-3 py-1.5 rounded-lg bg-bg border border-border text-xs font-mono text-text-main"
              />
            </div>
            <div class="space-y-1">
              <label for="saml-issuer" class="block font-semibold text-text-muted">SP Entity ID / Issuer</label>
              <input
                id="saml-issuer"
                type="text"
                bind:value={samlIssuer}
                placeholder="https://dbusvn.local"
                class="w-full px-3 py-1.5 rounded-lg bg-bg border border-border text-xs font-mono text-text-main"
              />
            </div>
            <div class="space-y-1">
              <label for="saml-cert" class="block font-semibold text-text-muted">X.509 Certificate (PEM)</label>
              <textarea
                id="saml-cert"
                bind:value={samlCert}
                rows={3}
                placeholder="-----BEGIN CERTIFICATE-----&#10;...&#10;-----END CERTIFICATE-----"
                class="w-full p-2.5 rounded-lg bg-bg border border-border text-xs font-mono text-text-main"
              ></textarea>
            </div>
          </div>
        {/if}

        {#if authMode !== 'password'}
          <div class="space-y-2 pt-2 border-t border-border/60">
            <div class="flex flex-wrap items-center gap-2">
              <button
                type="button"
                onclick={testConnection}
                disabled={ssoTesting}
                class="inline-flex items-center gap-1.5 rounded-lg border border-border bg-surface-2 px-3 py-1.5 text-xs font-medium text-text-main transition-colors hover:border-brand-500/40 disabled:opacity-50 cursor-pointer"
              >
                {ssoTesting ? 'Testing…' : 'Test Connection'}
              </button>
              {#if ssoTestState === 'ok'}
                <span class="text-xs font-medium text-success">{ssoTestMessage}</span>
              {:else if ssoTestState === 'error'}
                <span class="text-xs font-medium text-error" role="alert">{ssoTestMessage}</span>
              {/if}
            </div>
            <p class="text-[11px] text-text-subtle">
              Test the connection before saving SSO-only mode. The test checks the configuration and lets
              you save without locking yourself out.
            </p>
          </div>
        {/if}
      </div>
    </Card>
