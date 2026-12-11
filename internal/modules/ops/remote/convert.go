package remote

func (h Host) View(keyName string) HostResponse {
	return HostResponse{
		ID:          h.ID,
		Name:        h.Name,
		Host:        h.Address,
		Port:        h.Port,
		Username:    h.Username,
		AuthMode:    h.AuthMode,
		HasPassword: h.PasswordEnc != "",
		KeyID:       h.KeyID,
		KeyName:     keyName,
		HostKey:     h.HostKey,
		HostKeyType: h.HostKeyType,
		UpdatedAt:   h.UpdatedAt,
	}
}

func (k Key) View() KeyResponse {
	return KeyResponse{
		ID:          k.ID,
		Name:        k.Name,
		Type:        k.Type,
		Fingerprint: k.Fingerprint,
		PublicKey:   k.Public,
		UpdatedAt:   k.UpdatedAt,
	}
}
