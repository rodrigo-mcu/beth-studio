import { useEffect, useState } from "react";
import type { Connection } from "./connection";
import { TASKS_CHANGED_EVENT, type TasksView } from "./gitTasks";

/** A opção "Tarefas isoladas" está ligada? (leitura leve, sem o git de cada tarefa) */
export function useGitTasksEnabled(conn: Connection): boolean {
  const [on, setOn] = useState(false);
  useEffect(() => {
    let live = true;
    const load = () =>
      conn
        .api<TasksView>("/api/tasks?light=1")
        .then((v) => live && setOn(!!v.enabled))
        .catch(() => live && setOn(false));
    void load();
    window.addEventListener(TASKS_CHANGED_EVENT, load);
    return () => {
      live = false;
      window.removeEventListener(TASKS_CHANGED_EVENT, load);
    };
  }, [conn]);
  return on;
}

export function announceTasksChanged() {
  window.dispatchEvent(new Event(TASKS_CHANGED_EVENT));
}
