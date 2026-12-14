package desktop

func (h Host) View() HostResponse {
	return HostResponse{
		ID:          h.ID,
		Name:        h.Name,
		Host:        h.Address,
		Port:        h.Port,
		Username:    h.Username,
		Domain:      h.Domain,
		HasPassword: h.PasswordEnc != "",
		UpdatedAt:   h.UpdatedAt,
	}
}
