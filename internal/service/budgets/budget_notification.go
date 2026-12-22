package budgets

// createNotification implements the CreateNotification API.
func (s *Service) createNotification(req *CreateNotificationRequest) (*EmptyResponse, error) {
	if err := validateBudgetName(req.BudgetName); err != nil {
		return nil, err
	}

	if err := validateNotification(req.Notification); err != nil {
		return nil, err
	}

	if err := validateSubscribers(req.Subscribers); err != nil {
		return nil, err
	}

	if err := s.storage.CreateNotification(req.BudgetName, req.Notification, req.Subscribers); err != nil {
		return nil, err
	}

	return &EmptyResponse{}, nil
}

// updateNotification implements the UpdateNotification API.
func (s *Service) updateNotification(req *UpdateNotificationRequest) (*EmptyResponse, error) {
	if err := validateBudgetName(req.BudgetName); err != nil {
		return nil, err
	}

	if err := validateNotification(req.OldNotification); err != nil {
		return nil, err
	}

	if err := validateNotification(req.NewNotification); err != nil {
		return nil, err
	}

	if err := s.storage.UpdateNotification(req.BudgetName, req.OldNotification, req.NewNotification); err != nil {
		return nil, err
	}

	return &EmptyResponse{}, nil
}

// deleteNotification implements the DeleteNotification API.
func (s *Service) deleteNotification(req *DeleteNotificationRequest) (*EmptyResponse, error) {
	if err := validateBudgetName(req.BudgetName); err != nil {
		return nil, err
	}

	if err := validateNotification(req.Notification); err != nil {
		return nil, err
	}

	if err := s.storage.DeleteNotification(req.BudgetName, req.Notification); err != nil {
		return nil, err
	}

	return &EmptyResponse{}, nil
}

// describeNotificationsForBudget implements the DescribeNotificationsForBudget API.
func (s *Service) describeNotificationsForBudget(req *DescribeNotificationsForBudgetRequest) (*DescribeNotificationsForBudgetResponse, error) {
	if err := validateBudgetName(req.BudgetName); err != nil {
		return nil, err
	}

	pageSize, err := validateMaxResults(req.MaxResults, defaultPageSize, maxPageSize)
	if err != nil {
		return nil, err
	}

	notifications, lerr := s.storage.ListNotifications(req.BudgetName)
	if lerr != nil {
		return nil, lerr
	}

	page, next, err := paginate(notifications, pageSize, req.NextToken)
	if err != nil {
		return nil, err
	}

	return &DescribeNotificationsForBudgetResponse{Notifications: page, NextToken: next}, nil
}

// describeBudgetNotificationsForAccount implements the DescribeBudgetNotificationsForAccount API.
func (s *Service) describeBudgetNotificationsForAccount(req *DescribeBudgetNotificationsForAccountRequest) (*DescribeBudgetNotificationsForAccountResponse, error) {
	pageSize, err := validateMaxResults(req.MaxResults, defaultAccountNotifs, maxAccountNotifs)
	if err != nil {
		return nil, err
	}

	if err := validateFilterMetrics(req.Metrics); err != nil {
		return nil, err
	}

	page, next, err := paginate(s.storage.ListAccountNotifications(req.Metrics), pageSize, req.NextToken)
	if err != nil {
		return nil, err
	}

	return &DescribeBudgetNotificationsForAccountResponse{BudgetNotificationsForAccount: page, NextToken: next}, nil
}

// createSubscriber implements the CreateSubscriber API.
func (s *Service) createSubscriber(req *CreateSubscriberRequest) (*EmptyResponse, error) {
	if err := validateBudgetName(req.BudgetName); err != nil {
		return nil, err
	}

	if err := validateNotification(req.Notification); err != nil {
		return nil, err
	}

	if err := validateSubscriber(req.Subscriber); err != nil {
		return nil, err
	}

	if err := s.storage.CreateSubscriber(req.BudgetName, req.Notification, req.Subscriber); err != nil {
		return nil, err
	}

	return &EmptyResponse{}, nil
}

// updateSubscriber implements the UpdateSubscriber API.
func (s *Service) updateSubscriber(req *UpdateSubscriberRequest) (*EmptyResponse, error) {
	if err := validateBudgetName(req.BudgetName); err != nil {
		return nil, err
	}

	if err := validateNotification(req.Notification); err != nil {
		return nil, err
	}

	if err := validateSubscriber(req.OldSubscriber); err != nil {
		return nil, err
	}

	if err := validateSubscriber(req.NewSubscriber); err != nil {
		return nil, err
	}

	if err := s.storage.UpdateSubscriber(req.BudgetName, req.Notification, req.OldSubscriber, req.NewSubscriber); err != nil {
		return nil, err
	}

	return &EmptyResponse{}, nil
}

// deleteSubscriber implements the DeleteSubscriber API.
func (s *Service) deleteSubscriber(req *DeleteSubscriberRequest) (*EmptyResponse, error) {
	if err := validateBudgetName(req.BudgetName); err != nil {
		return nil, err
	}

	if err := validateNotification(req.Notification); err != nil {
		return nil, err
	}

	if err := validateSubscriber(req.Subscriber); err != nil {
		return nil, err
	}

	if err := s.storage.DeleteSubscriber(req.BudgetName, req.Notification, req.Subscriber); err != nil {
		return nil, err
	}

	return &EmptyResponse{}, nil
}

// describeSubscribersForNotification implements the DescribeSubscribersForNotification API.
func (s *Service) describeSubscribersForNotification(req *DescribeSubscribersForNotificationRequest) (*DescribeSubscribersForNotificationResponse, error) {
	if err := validateBudgetName(req.BudgetName); err != nil {
		return nil, err
	}

	if err := validateNotification(req.Notification); err != nil {
		return nil, err
	}

	pageSize, err := validateMaxResults(req.MaxResults, defaultPageSize, maxPageSize)
	if err != nil {
		return nil, err
	}

	subscribers, lerr := s.storage.ListSubscribers(req.BudgetName, req.Notification)
	if lerr != nil {
		return nil, lerr
	}

	page, next, err := paginate(subscribers, pageSize, req.NextToken)
	if err != nil {
		return nil, err
	}

	return &DescribeSubscribersForNotificationResponse{Subscribers: page, NextToken: next}, nil
}
