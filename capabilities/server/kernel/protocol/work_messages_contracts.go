package protocol

import "platformserver/platform"

const (
	PushDeliveryProtocol        = "push.delivery/1"
	MessagingBridgeProtocol     = "messaging.bridge/1"
	SchemaMessageIngestExternal = "work.message.ingestExternal"
)

func PushDeliveryContract() ProtocolContract {
	return ProtocolContract{
		Name:        "push.delivery",
		Major:       1,
		Title:       "Mobile push delivery",
		Description: "Deliver workspace message and approval alerts to mobile devices when a recipient is offline and outside quiet hours.",
		Actions: []ContractAction{
			{
				Name:        "send",
				Title:       "Send push notification",
				Description: "Deliver an encrypted or redacted push notification payload to registered devices of a member.",
				Payload: []platform.Field{
					{Name: "member", Type: "string", Required: true, Description: "Recipient member ID"},
					{Name: "channel", Type: "string", Required: true, Description: "Source channel ID"},
					{Name: "message_id", Type: "string", Required: true, Description: "Source message ID"},
					{Name: "title", Type: "string", Required: true, Description: "Push alert title"},
					{Name: "body", Type: "string", Description: "Redacted preview text"},
					{Name: "deep_link", Type: "string", Description: "Workspace destination path"},
				},
			},
			{
				Name:        "register_device",
				Title:       "Register device token",
				Description: "Bind a mobile push token to the calling member.",
				Payload: []platform.Field{
					{Name: "platform", Type: "string", Required: true, Choices: []string{"ios", "android", "web"}, Description: "Device platform"},
					{Name: "token", Type: "string", Required: true, Description: "Provider device push token"},
				},
			},
			{
				Name:        "revoke_device",
				Title:       "Revoke device token",
				Description: "Unbind a mobile push token on sign-out or session revocation.",
				Payload: []platform.Field{
					{Name: "token", Type: "string", Required: true, Description: "Provider device push token"},
				},
			},
		},
		Tests: []ContractTest{
			{
				Name:   "send_probe",
				Title:  "Deliver push alert",
				Action: "send",
				Payload: map[string]any{
					"member":     "member-1",
					"channel":    "ch-1",
					"message_id": "msg-1",
					"title":      "New mention",
				},
				Expect: []string{"delivered"},
			},
		},
	}
}

func MessagingBridgeContract() ProtocolContract {
	return ProtocolContract{
		Name:        "messaging.bridge",
		Major:       1,
		Title:       "External messaging bridge",
		Description: "Synchronize authorized channel conversations and actionable cards with external enterprise IM gateways.",
		Actions: []ContractAction{
			{
				Name:        "deliver",
				Title:       "Deliver outbound message",
				Description: "Forward an accepted workspace channel message or card summary to a bound external chat room.",
				Payload: []platform.Field{
					{Name: "channel", Type: "string", Required: true, Description: "Workspace channel ID"},
					{Name: "message_id", Type: "string", Required: true, Description: "Workspace message ID"},
					{Name: "by", Type: "string", Required: true, Description: "Sender member ID"},
					{Name: "body", Type: "longtext", Description: "Markdown body"},
					{Name: "refs", Type: "string[]", Description: "Referenced <type>/<id> business objects"},
				},
			},
			{
				Name:        "sync_channel",
				Title:       "Bind external room",
				Description: "Associate a workspace channel with an external group chat identifier.",
				Payload: []platform.Field{
					{Name: "channel", Type: "string", Required: true, Description: "Workspace channel ID"},
					{Name: "external_room_id", Type: "string", Required: true, Description: "External chat room ID"},
				},
			},
		},
		Events: []platform.ProtocolEvent{
			{Name: "inbound", Title: "Inbound external message"},
		},
		Tests: []ContractTest{
			{
				Name:   "deliver_probe",
				Title:  "Deliver bridged message",
				Action: "deliver",
				Payload: map[string]any{
					"channel":    "ch-1",
					"message_id": "msg-1",
					"by":         "member-1",
					"body":       "Order approved",
				},
				Expect: []string{"external_message_id"},
			},
		},
	}
}
