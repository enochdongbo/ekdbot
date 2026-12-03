<script lang="ts">
  import { onDestroy, onMount } from "svelte";
  import { createChatMessage, listChatConversations, listChatMessages } from "../api";
  import type { ChatConversation, ChatMessage } from "../types";

  const titlePrefix = "Background task: ";
  const maxVisibleJobs = 10;

  type BackgroundJob = {
    conversation: ChatConversation;
    request?: ChatMessage;
    response?: ChatMessage;
  };

  let jobs = $state<BackgroundJob[]>([]);
  let title = $state("");
  let details = $state("");
  let idempotencyKey = $state("");
  let loading = $state(true);
  let refreshing = false;
  let submitting = $state(false);
  let errorMessage = $state("");
  let pollTimer: ReturnType<typeof setTimeout> | undefined;

  onMount(() => {
    void refreshJobs();
  });

  onDestroy(() => {
    clearTimeout(pollTimer);
  });

  async function refreshJobs(showLoading = true) {
    if (refreshing) return;
    refreshing = true;
    clearTimeout(pollTimer);
    if (showLoading) loading = true;
    errorMessage = "";
    try {
      const page = await listChatConversations("", 100);
      const conversations = page.conversations
        .filter((conversation) => conversation.title.startsWith(titlePrefix))
        .slice(0, maxVisibleJobs);
      jobs = await Promise.all(
        conversations.map(async (conversation) => {
          const messagePage = await listChatMessages(conversation.id);
          const messages = messagePage.messages;
          return {
            conversation,
            request: messages.slice().reverse().find((message) => message.role === "user"),
            response: messages.slice().reverse().find((message) => message.role === "assistant")
          };
        })
      );
      schedulePoll();
    } catch (error) {
      errorMessage = error instanceof Error ? error.message : "Could not load background work.";
    } finally {
      loading = false;
      refreshing = false;
    }
  }

  function schedulePoll() {
    clearTimeout(pollTimer);
    if (!jobs.some((job) => job.request?.status === "pending" || job.request?.status === "leased")) return;
    pollTimer = setTimeout(() => void refreshJobs(false), 3500);
  }

  async function submit(event: SubmitEvent) {
    event.preventDefault();
    const taskTitle = title.trim();
    const taskDetails = details.trim();
    if (!taskTitle || !taskDetails || submitting) return;

    submitting = true;
    errorMessage = "";
    try {
      idempotencyKey ||= crypto.randomUUID();
      await createChatMessage(
        { content: `${titlePrefix}${taskTitle}\n\n${taskDetails}` },
        idempotencyKey
      );
      title = "";
      details = "";
      idempotencyKey = "";
      await refreshJobs();
    } catch (error) {
      errorMessage = error instanceof Error ? error.message : "Could not queue this request.";
    } finally {
      submitting = false;
    }
  }

  function statusLabel(status?: ChatMessage["status"]): string {
    switch (status) {
      case "pending":
        return "Queued";
      case "leased":
        return "In progress";
      case "completed":
        return "Complete";
      case "failed":
        return "Failed";
      default:
        return "Waiting for status";
    }
  }

  function statusStyle(status?: ChatMessage["status"]): string {
    if (status === "completed") return "bg-emerald-50 text-emerald-800";
    if (status === "failed") return "bg-rose-50 text-rose-800";
    if (status === "leased") return "bg-sky-50 text-sky-800";
    return "bg-amber-50 text-amber-800";
  }

  function displayTitle(conversation: ChatConversation): string {
    return conversation.title.slice(titlePrefix.length) || "Untitled request";
  }

  function displayRequest(job: BackgroundJob): string {
    if (!job.request) return "";
    const requestPrefix = `${titlePrefix}${displayTitle(job.conversation)}\n\n`;
    return job.request.content.startsWith(requestPrefix)
      ? job.request.content.slice(requestPrefix.length)
      : job.request.content;
  }
</script>

<div class="min-h-0 flex-1 overflow-y-auto">
  <div class="grid gap-6 xl:grid-cols-[minmax(0,0.85fr)_minmax(0,1.15fr)]">
    <section class="h-fit rounded-2xl border border-slate-200 bg-white p-5 shadow-sm shadow-slate-900/[0.03] sm:p-7">
      <div class="mb-6">
        <p class="text-xs font-semibold uppercase tracking-[0.15em] text-emerald-700">Background work</p>
        <h2 class="mt-2 text-lg font-semibold text-slate-950">Queue an assistant request</h2>
        <p class="mt-2 text-sm leading-6 text-slate-600">
          Requests are processed by the configured chat worker and model when the worker is online. Worker
          availability is not shown here yet. The assistant can analyze and draft, but it cannot run commands
          or change workspace files.
        </p>
      </div>

      <form class="space-y-4" onsubmit={submit}>
        <label class="block">
          <span class="mb-2 block text-xs font-medium text-slate-800">Request title</span>
          <input
            bind:value={title}
            class="w-full rounded-lg border border-slate-200 px-3.5 py-3 text-sm text-slate-950 placeholder:text-slate-400"
            disabled={submitting}
            maxlength="63"
            oninput={() => (idempotencyKey = "")}
            placeholder="Review the migration plan"
            required
          />
        </label>
        <label class="block">
          <span class="mb-2 block text-xs font-medium text-slate-800">What should the assistant do?</span>
          <textarea
            bind:value={details}
            class="min-h-36 w-full resize-y rounded-lg border border-slate-200 px-3.5 py-3 text-sm leading-5 text-slate-950 placeholder:text-slate-400"
            disabled={submitting}
            maxlength="12000"
            oninput={() => (idempotencyKey = "")}
            placeholder="Describe the question, context, and the result you need..."
            required
            rows="6"
          ></textarea>
        </label>
        <button
          class="w-full rounded-lg bg-emerald-800 px-4 py-3 text-sm font-semibold text-white transition hover:bg-emerald-900 disabled:cursor-wait disabled:opacity-60"
          disabled={submitting || !title.trim() || !details.trim()}
          type="submit"
        >{submitting ? "Queueing request..." : "Queue background request"}</button>
      </form>

      {#if errorMessage}
        <div class="mt-4 flex items-start justify-between gap-4 rounded-xl border border-rose-200 bg-rose-50 px-4 py-3 text-sm text-rose-800" role="alert">
          <p>{errorMessage}</p>
          <button class="shrink-0 font-semibold underline" onclick={() => void refreshJobs()} type="button">Retry</button>
        </div>
      {/if}
    </section>

    <section class="min-h-80 rounded-2xl border border-slate-200 bg-white p-5 shadow-sm shadow-slate-900/[0.03] sm:p-7">
      <div class="mb-5 flex items-center justify-between gap-3">
        <div>
          <p class="text-xs font-semibold uppercase tracking-[0.15em] text-emerald-700">Queue</p>
          <h2 class="mt-2 text-lg font-semibold text-slate-950">Recent requests</h2>
        </div>
        <button
          class="rounded-lg border border-slate-200 px-3 py-2 text-xs font-semibold text-slate-700 transition hover:bg-slate-50 disabled:opacity-60"
          disabled={loading}
          onclick={() => void refreshJobs()}
          type="button"
        >{loading ? "Loading..." : "Refresh"}</button>
      </div>

      {#if loading && jobs.length === 0}
        <p class="rounded-xl bg-slate-50 px-4 py-5 text-sm text-slate-600">Loading background requests...</p>
      {:else if jobs.length === 0}
        <div class="rounded-xl border border-dashed border-slate-300 bg-slate-50 px-4 py-8 text-center">
          <p class="text-sm font-medium text-slate-800">No background requests yet</p>
          <p class="mt-1 text-xs leading-5 text-slate-500">Queue a request and its progress and response will appear here.</p>
        </div>
      {:else}
        <ul class="space-y-4" aria-live="polite">
          {#each jobs as job (job.conversation.id)}
            <li class="rounded-xl border border-slate-200 p-4">
              <div class="flex flex-wrap items-start justify-between gap-3">
                <h3 class="min-w-0 flex-1 text-sm font-semibold text-slate-950">{displayTitle(job.conversation)}</h3>
                <span class={`rounded-full px-2.5 py-1 text-[11px] font-semibold ${statusStyle(job.request?.status)}`}>
                  {statusLabel(job.request?.status)}
                </span>
              </div>
              {#if job.request}
                <p class="mt-3 whitespace-pre-wrap break-words text-xs leading-5 text-slate-600">{displayRequest(job)}</p>
              {/if}
              {#if job.response}
                <div class="mt-4 border-t border-slate-100 pt-4">
                  <p class="mb-2 text-[11px] font-semibold uppercase tracking-wide text-emerald-700">Assistant response</p>
                  <p class="whitespace-pre-wrap break-words text-sm leading-6 text-slate-800">{job.response.content}</p>
                </div>
              {:else if job.request?.status === "failed"}
                <p class="mt-3 text-xs leading-5 text-rose-700">The worker could not complete this request. Queue a new request to try again.</p>
              {:else}
                <p class="mt-3 text-xs leading-5 text-slate-500">
                  Waiting for the worker. If this remains queued, check that the agent worker is online.
                </p>
              {/if}
            </li>
          {/each}
        </ul>
      {/if}
    </section>
  </div>
</div>
