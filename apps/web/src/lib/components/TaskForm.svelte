<script lang="ts">
  import type { CreateTaskInput } from "../types";

  let { submitting, onCreate }: {
    submitting: boolean;
    onCreate: (input: CreateTaskInput, idempotencyKey: string) => Promise<boolean>;
  } = $props();

  let title = $state("");
  let description = $state("");
  let idempotencyKey = $state("");

  async function submit(event: SubmitEvent) {
    event.preventDefault();
    idempotencyKey ||= crypto.randomUUID();
    const created = await onCreate(
      { title: title.trim(), description: description.trim() },
      idempotencyKey
    );
    if (created) {
      title = "";
      description = "";
      idempotencyKey = "";
    }
  }
</script>

<section class="h-fit rounded-2xl border border-slate-200 bg-white p-5 shadow-sm shadow-slate-900/[0.03] sm:p-7">
  <div class="mb-6">
    <p class="text-xs font-semibold uppercase tracking-[0.15em] text-emerald-700">New work</p>
    <h2 class="mt-2 text-lg font-semibold text-slate-950">Create a task</h2>
    <p class="mt-1 text-xs leading-5 text-slate-500">Capture work for planning. Tasks in this inbox are not automatically sent to an agent.</p>
  </div>
  <form class="space-y-4" onsubmit={submit}>
    <label class="block">
      <span class="mb-2 block text-xs font-medium text-slate-800">Task title</span>
      <input
        bind:value={title}
        class="w-full rounded-lg border border-slate-200 px-3.5 py-3 text-sm text-slate-950 placeholder:text-slate-400"
        disabled={submitting}
        maxlength="160"
        oninput={() => (idempotencyKey = "")}
        placeholder="What needs to be done?"
        required
      />
    </label>
    <label class="block">
      <span class="mb-2 block text-xs font-medium text-slate-800">Details <span class="font-normal text-slate-400">optional</span></span>
      <textarea
        bind:value={description}
        class="min-h-32 w-full resize-y rounded-lg border border-slate-200 px-3.5 py-3 text-sm leading-5 text-slate-950 placeholder:text-slate-400"
        disabled={submitting}
        maxlength="20000"
        oninput={() => (idempotencyKey = "")}
        placeholder="Describe the goal, context, and expected result..."
        rows="5"
      ></textarea>
    </label>
    <button
      class="w-full rounded-lg bg-emerald-800 px-4 py-3 text-sm font-semibold text-white transition hover:bg-emerald-900 disabled:cursor-wait disabled:opacity-60"
      disabled={submitting || !title.trim()}
      type="submit"
    >{submitting ? "Adding task..." : "Add to task inbox"}</button>
  </form>
</section>
