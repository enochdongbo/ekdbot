<script lang="ts">
  let { message, onRetry }: {
    message: string;
    onRetry: () => void;
  } = $props();
</script>

<main class="grid min-h-screen place-items-center px-6">
  <section class="max-w-md rounded-2xl border border-rose-200 bg-white p-7 shadow-lg">
    <p class="text-xs font-semibold uppercase tracking-widest text-rose-700">Connection issue</p>
    <h1 class="mt-2 text-xl font-semibold text-slate-950">Could not reach EKDBot</h1>
    <p class="mt-3 text-sm leading-6 text-slate-600">{message}</p>
    <button class="mt-5 rounded-lg bg-emerald-800 px-4 py-2.5 text-sm font-semibold text-white hover:bg-emerald-900" onclick={onRetry} type="button">
      Try again
    </button>
  </section>
</main>
