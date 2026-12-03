<script lang="ts">
  import type { Task } from "../types";

  let { tasks, loading, loadingMore, nextCursor, onRefresh, onLoadMore }: {
    tasks: Task[];
    loading: boolean;
    loadingMore: boolean;
    nextCursor: string;
    onRefresh: () => void;
    onLoadMore: () => void;
  } = $props();

  function formatDate(value: string): string {
    const date = new Date(value);
    return Number.isNaN(date.getTime())
      ? "Date unavailable"
      : new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" }).format(date);
  }
</script>

<section class="rounded-2xl border border-slate-200 bg-white p-5 shadow-sm shadow-slate-900/[0.03] sm:p-7">
  <div class="mb-6 flex items-center justify-between">
    <div>
      <h2 class="text-lg font-semibold text-slate-950">Recent tasks</h2>
      <p class="mt-1 text-xs text-slate-500">Your latest submitted work</p>
    </div>
    <button
      aria-label="Refresh tasks"
      class="grid size-9 place-items-center rounded-lg border border-slate-200 text-slate-600 transition hover:bg-slate-50"
      disabled={loading}
      onclick={onRefresh}
      type="button"
    >&orarr;</button>
  </div>

  {#if loading}
    <p class="py-12 text-center text-sm text-slate-500">Loading tasks...</p>
  {:else if tasks.length === 0}
    <div class="rounded-xl border border-dashed border-slate-300 bg-slate-50/70 px-5 py-12 text-center">
      <div class="mx-auto grid size-11 place-items-center rounded-xl bg-white text-xl text-emerald-800 shadow-sm" aria-hidden="true">&loz;</div>
      <h3 class="mt-4 text-sm font-semibold text-slate-900">Your inbox is clear</h3>
      <p class="mx-auto mt-2 max-w-xs text-xs leading-5 text-slate-500">Add a task to start building your EKDBot work queue.</p>
    </div>
  {:else}
    <ul class="divide-y divide-slate-100">
      {#each tasks as task (task.id)}
        <li class="py-4 first:pt-0 last:pb-0">
          <div class="flex items-start justify-between gap-4">
            <div class="min-w-0">
              <h3 class="break-words text-sm font-semibold text-slate-900">{task.title}</h3>
              {#if task.description}
                <p class="mt-1 whitespace-pre-wrap break-words text-xs leading-5 text-slate-600">{task.description}</p>
              {/if}
              <p class="mt-2 text-[11px] text-slate-400">{formatDate(task.created_at)}</p>
            </div>
            <span class="shrink-0 rounded-full bg-amber-50 px-2.5 py-1 text-[10px] font-semibold uppercase tracking-wide text-amber-800">{task.status}</span>
          </div>
        </li>
      {/each}
    </ul>
  {/if}

  {#if nextCursor}
    <button
      class="mt-5 w-full rounded-lg border border-slate-200 px-4 py-2.5 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-60"
      disabled={loadingMore}
      onclick={onLoadMore}
      type="button"
    >{loadingMore ? "Loading..." : "Load older tasks"}</button>
  {/if}
</section>
