import type {
  ChatConversation,
  ChatConversationPage,
  ChatMessage,
  ChatMessagePage,
  CreateChatMessageInput,
  CreateTaskInput,
  Session,
  Task,
  TaskPage
} from "./types";

export const DEFAULT_TASK_PAGE_SIZE = 25;

export class APIError extends Error {
  constructor(
    message: string,
    readonly status: number,
    readonly requestID?: string
  ) {
    super(message);
    this.name = "APIError";
  }
}

async function request(path: string, init?: RequestInit): Promise<Response> {
  const response = await fetch(path, {
    credentials: "same-origin",
    ...init
  });
  if (!response.ok) {
    let detail = "The request could not be completed.";
    let requestID: string | undefined;
    try {
      const problem: unknown = await response.json();
      if (isRecord(problem)) {
        if (typeof problem.detail === "string") detail = problem.detail;
        if (typeof problem.request_id === "string") requestID = problem.request_id;
      }
    } catch {
      detail = "The server returned an invalid error response.";
    }
    throw new APIError(requestID ? `${detail} (request ${requestID})` : detail, response.status, requestID);
  }
  return response;
}

export async function getSession(): Promise<Session> {
  const result: unknown = await (await request("/v1/auth/session")).json();
  if (!isRecord(result) || typeof result.email !== "string") {
    throw new Error("The server returned an invalid session response.");
  }
  return { email: result.email };
}

export async function requestMagicLink(email: string): Promise<void> {
  await request("/v1/auth/magic-links", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ email })
  });
}

export async function signOut(): Promise<void> {
  await request("/v1/auth/logout", { method: "POST" });
}

export async function listTasks(cursor = ""): Promise<TaskPage> {
  const query = new URLSearchParams({ limit: String(DEFAULT_TASK_PAGE_SIZE) });
  if (cursor) query.set("cursor", cursor);
  const result: unknown = await (await request(`/v1/tasks?${query}`)).json();
  if (!isRecord(result) || !Array.isArray(result.tasks) || !result.tasks.every(isTask)) {
    throw new Error("The server returned an invalid task list.");
  }
  if (result.next_cursor !== undefined && typeof result.next_cursor !== "string") {
    throw new Error("The server returned an invalid task cursor.");
  }
  return {
    tasks: result.tasks,
    ...(typeof result.next_cursor === "string" ? { next_cursor: result.next_cursor } : {})
  };
}

export async function createTask(input: CreateTaskInput, idempotencyKey: string): Promise<Task> {
  const result: unknown = await (
    await request("/v1/tasks", {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        "Idempotency-Key": idempotencyKey
      },
      body: JSON.stringify(input)
    })
  ).json();
  if (!isRecord(result) || !isTask(result.task)) {
    throw new Error("The server returned an invalid created task.");
  }
  return result.task;
}

export async function listChatConversations(
  cursor = "",
  limit = DEFAULT_TASK_PAGE_SIZE
): Promise<ChatConversationPage> {
  if (!Number.isInteger(limit) || limit < 1 || limit > 100) {
    throw new Error("Conversation page size must be an integer from 1 to 100.");
  }
  const query = new URLSearchParams({ limit: String(limit) });
  if (cursor) query.set("cursor", cursor);
  const result: unknown = await (await request(`/v1/chat/conversations?${query}`)).json();
  if (!isRecord(result) || !Array.isArray(result.conversations) || !result.conversations.every(isChatConversation)) {
    throw new Error("The server returned an invalid conversation list.");
  }
  if (result.next_cursor !== undefined && typeof result.next_cursor !== "string") {
    throw new Error("The server returned an invalid conversation cursor.");
  }
  return {
    conversations: result.conversations,
    ...(typeof result.next_cursor === "string" ? { next_cursor: result.next_cursor } : {})
  };
}

export async function listChatMessages(conversationID: string, cursor = ""): Promise<ChatMessagePage> {
  const query = new URLSearchParams({ limit: "100" });
  if (cursor) query.set("cursor", cursor);
  const result: unknown = await (
    await request(`/v1/chat/conversations/${encodeURIComponent(conversationID)}/messages?${query}`)
  ).json();
  if (!isRecord(result) || !Array.isArray(result.messages) || !result.messages.every(isChatMessage)) {
    throw new Error("The server returned an invalid chat message list.");
  }
  if (result.next_cursor !== undefined && typeof result.next_cursor !== "string") {
    throw new Error("The server returned an invalid message cursor.");
  }
  return {
    messages: result.messages,
    ...(typeof result.next_cursor === "string" ? { next_cursor: result.next_cursor } : {})
  };
}

export async function createChatMessage(input: CreateChatMessageInput, idempotencyKey: string): Promise<{
  conversation: ChatConversation;
  message: ChatMessage;
}> {
  const result: unknown = await (
    await request("/v1/chat/messages", {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        "Idempotency-Key": idempotencyKey
      },
      body: JSON.stringify(input)
    })
  ).json();
  if (!isRecord(result) || !isChatConversation(result.conversation) || !isChatMessage(result.message)) {
    throw new Error("The server returned an invalid chat message response.");
  }
  return { conversation: result.conversation, message: result.message };
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isChatConversation(value: unknown): value is ChatConversation {
  return (
    isRecord(value) &&
    typeof value.id === "string" &&
    typeof value.title === "string" &&
    typeof value.created_at === "string" &&
    typeof value.updated_at === "string"
  );
}

function isChatMessage(value: unknown): value is ChatMessage {
  return (
    isRecord(value) &&
    typeof value.id === "string" &&
    typeof value.conversation_id === "string" &&
    (value.role === "user" || value.role === "assistant") &&
    typeof value.content === "string" &&
    (value.status === "pending" ||
      value.status === "leased" ||
      value.status === "completed" ||
      value.status === "failed") &&
    typeof value.created_at === "string" &&
    typeof value.updated_at === "string"
  );
}

function isTask(value: unknown): value is Task {
  return (
    isRecord(value) &&
    typeof value.id === "string" &&
    typeof value.title === "string" &&
    typeof value.description === "string" &&
    typeof value.status === "string" &&
    typeof value.created_at === "string" &&
    typeof value.updated_at === "string"
  );
}
