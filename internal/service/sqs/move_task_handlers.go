package sqs

import "net/http"

const reasonListedTasksRange = "Must be between 1 and 10, if provided."

// ListDeadLetterSourceQueues handles the ListDeadLetterSourceQueues action.
func (s *Service) ListDeadLetterSourceQueues(w http.ResponseWriter, r *http.Request) {
	var req ListDeadLetterSourceQueuesRequest
	if !decodeSQSRequest(w, r, &req) {
		return
	}

	if !requireSQSParameter(w, req.QueueURL, "QueueUrl") {
		return
	}

	urls, err := s.storage.ListDeadLetterSourceQueues(r.Context(), req.QueueURL)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	urls, nextToken, pageErr := pageQueueURLs(urls, &ListQueuesRequest{MaxResults: req.MaxResults, NextToken: req.NextToken})
	if pageErr != nil {
		writeStorageError(w, pageErr)

		return
	}

	for i, u := range urls {
		urls[i] = requestQueueURL(r, u)
	}

	writeJSONResponse(w, ListDeadLetterSourceQueuesResponse{QueueURLs: urls, NextToken: nextToken})
}

// StartMessageMoveTask handles the StartMessageMoveTask action.
func (s *Service) StartMessageMoveTask(w http.ResponseWriter, r *http.Request) {
	var req StartMessageMoveTaskRequest
	if !decodeSQSRequest(w, r, &req) {
		return
	}

	if !requireSQSParameter(w, req.SourceARN, "SourceArn") {
		return
	}

	handle, err := s.storage.StartMessageMoveTask(r.Context(), req.SourceARN, req.DestinationARN, req.MaxNumberOfMessagesPerSecond)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, StartMessageMoveTaskResponse{TaskHandle: handle})
}

// ListMessageMoveTasks handles the ListMessageMoveTasks action.
func (s *Service) ListMessageMoveTasks(w http.ResponseWriter, r *http.Request) {
	var req ListMessageMoveTasksRequest
	if !decodeSQSRequest(w, r, &req) {
		return
	}

	if !requireSQSParameter(w, req.SourceARN, "SourceArn") {
		return
	}

	// Only the most recent task is listed unless more are asked for.
	limit := 1
	if req.MaxResults != nil {
		limit = *req.MaxResults
	}

	if limit < 1 || limit > maxListedMoveTasks {
		writeStorageError(w, outOfRangeError("MaxResults", limit, reasonListedTasksRange))

		return
	}

	tasks, err := s.storage.ListMessageMoveTasks(r.Context(), req.SourceARN, limit)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	results := make([]ListMessageMoveTasksResultEntry, len(tasks))
	for i := range tasks {
		results[i] = moveTaskResult(&tasks[i])
	}

	writeJSONResponse(w, ListMessageMoveTasksResponse{Results: results})
}

func moveTaskResult(task *MoveTask) ListMessageMoveTasksResultEntry {
	result := ListMessageMoveTasksResultEntry{
		Status:                            task.Status,
		SourceARN:                         task.SourceARN,
		DestinationARN:                    task.DestinationARN,
		MaxNumberOfMessagesPerSecond:      task.Rate,
		ApproximateNumberOfMessagesMoved:  task.Moved,
		ApproximateNumberOfMessagesToMove: task.ToMove,
		FailureReason:                     task.FailureReason,
		StartedTimestamp:                  task.StartedAt.UnixMilli(),
	}

	if task.Status == moveTaskRunning {
		result.TaskHandle = task.Handle
	}

	return result
}

// CancelMessageMoveTask handles the CancelMessageMoveTask action.
func (s *Service) CancelMessageMoveTask(w http.ResponseWriter, r *http.Request) {
	var req CancelMessageMoveTaskRequest
	if !decodeSQSRequest(w, r, &req) {
		return
	}

	if !requireSQSParameter(w, req.TaskHandle, "TaskHandle") {
		return
	}

	moved, err := s.storage.CancelMessageMoveTask(r.Context(), req.TaskHandle)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, CancelMessageMoveTaskResponse{ApproximateNumberOfMessagesMoved: moved})
}
