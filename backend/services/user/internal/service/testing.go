package service

// SetRandHandleForTest 替換隨機 handle 產生器（僅供測試），回傳還原函式。
func SetRandHandleForTest(s *Service, f func() string) func() {
	old := s.randHandle
	s.randHandle = f
	return func() { s.randHandle = old }
}
