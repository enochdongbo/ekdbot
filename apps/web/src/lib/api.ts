import type { CreateTaskInput, Session, Task, TaskPage } from "./types";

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

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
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
