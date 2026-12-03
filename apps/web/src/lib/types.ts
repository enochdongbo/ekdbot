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
