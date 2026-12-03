<script lang="ts">
  import { requestMagicLink } from "../api";

  let email = $state("");
  let submitting = $state(false);
  let linkRequested = $state(false);
  let errorMessage = $state("");

  async function submit(event: SubmitEvent) {
    event.preventDefault();
    submitting = true;
    linkRequested = false;
    errorMessage = "";
    try {
      await requestMagicLink(email.trim());
      linkRequested = true;
    } catch (error) {
      errorMessage = error instanceof Error ? error.message : "The request could not be completed.";
    } finally {
      submitting = false;
    }
  }
</script>

<section class="relative w-full max-w-md rounded-3xl border border-white/80 bg-white/90 p-8 shadow-xl shadow-emerald-950/5 backdrop-blur sm:p-10">
  <div class="mb-9 flex items-center gap-3">
    <div class="grid size-11 place-items-center rounded-2xl bg-emerald-800 text-white">
      <span class="text-lg font-semibold">E</span>
    </div>
    <div>
      <p class="text-sm font-semibold tracking-wide text-emerald-950">EKD DIGITAL</p>
      <p class="text-xs text-slate-500">Control Plane</p>
    </div>
  </div>
  <p class="mb-2 text-xs font-semibold uppercase tracking-[0.18em] text-emerald-700">Private workspace</p>
  <h1 class="text-3xl font-semibold tracking-tight text-slate-950">Welcome back.</h1>
  <p class="mt-3 text-sm leading-6 text-slate-600">Sign in with a one-time email link. No password to remember.</p>

  <form class="mt-8 space-y-4" onsubmit={submit}>
    <label class="block">
      <span class="mb-2 block text-sm font-medium text-slate-800">Work email</span>
      <input
        bind:value={email}
        autocomplete="email"
        class="w-full rounded-xl border border-slate-200 bg-white px-4 py-3 text-sm text-slate-950 shadow-sm placeholder:text-slate-400"
        name="email"
        placeholder="you@company.com"
        required
        type="email"
      />
    </label>
    <button
      class="flex w-full items-center justify-center gap-2 rounded-xl bg-emerald-800 px-4 py-3 text-sm font-semibold text-white shadow-sm transition hover:bg-emerald-900 disabled:cursor-wait disabled:opacity-60"
      disabled={submitting}
      type="submit"
    >
      {submitting ? "Sending..." : "Email me a sign-in link"}
      <span aria-hidden="true">&rarr;</span>
    </button>
  </form>

  {#if linkRequested}
    <p class="mt-4 rounded-xl border border-emerald-200 bg-emerald-50 px-4 py-3 text-sm leading-5 text-emerald-900" role="status">
      If that address is authorized, a sign-in link is on its way.
    </p>
  {/if}
  {#if errorMessage}
    <p class="mt-4 rounded-xl border border-rose-200 bg-rose-50 px-4 py-3 text-sm leading-5 text-rose-800" role="alert">
      {errorMessage}
    </p>
  {/if}
  <p class="mt-8 text-center text-xs leading-5 text-slate-500">Access is limited to approved EKD Digital accounts.</p>
</section>
