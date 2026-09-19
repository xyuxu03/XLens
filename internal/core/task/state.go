package task

var taskTransitions = map[TaskStatus][]TaskStatus{
	TaskPending:    {TaskPlanning, TaskRunning, TaskCancelled},
	TaskPlanning:   {TaskRunning, TaskCancelled, TaskFailed},
	TaskRunning:    {TaskCancelling, TaskCompleted, TaskFailed, TaskCancelled},
	TaskCancelling: {TaskCancelled, TaskCompleted},
}

func CanTransition(from, to TaskStatus) bool {
	if from == to {
		return false
	}
	for _, next := range taskTransitions[from] {
		if next == to {
			return true
		}
	}
	return false
}
