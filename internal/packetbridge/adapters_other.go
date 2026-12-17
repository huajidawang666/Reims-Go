//go:build !windows

package packetbridge

import "context"

func wirelessNetwork(string, int) (string, bool) { return "", false }

func ListAdapters(context.Context) ([]Adapter, error) { return nil, Available() }

func adapterIsWireless(int) (bool, error) { return false, Available() }

func resolveInterface(string, int) (*adapterInterface, error) { return nil, Available() }
