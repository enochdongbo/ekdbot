export type Session = {
  email: string;
};

export type Task = {
  id: string;
  title: string;
  description: string;
  status: string;
  created_at: string;
  updated_at: string;
};

export type TaskPage = {
  tasks: Task[];
  next_cursor?: string;
};

export type CreateTaskInput = {
  title: string;
  description: string;
};

export type ChatConversation = {
  id: string;
  title: string;
  created_at: string;
  updated_at: string;
};

export type ChatMessage = {
  id: string;
  conversation_id: string;
  role: "user" | "assistant";
  content: string;
  status: "pending" | "leased" | "completed" | "failed";
  created_at: string;
  updated_at: string;
};

export type ChatConversationPage = {
  conversations: ChatConversation[];
  next_cursor?: string;
};

export type ChatMessagePage = {
  messages: ChatMessage[];
  next_cursor?: string;
};

export type CreateChatMessageInput = {
  conversation_id?: string;
  content?: string;
  audio_base64?: string;
};
