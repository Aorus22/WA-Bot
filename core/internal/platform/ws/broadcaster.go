package ws

// Broadcaster publishes real-time events to connected WebSocket clients.
type Broadcaster interface {
	BroadcastMessage(msgType string, payload interface{})
}

// UserBroadcaster extends Broadcaster with targeted user delivery.
type UserBroadcaster interface {
	Broadcaster
	SendMessageToUser(userID string, msgType string, payload interface{})
}
