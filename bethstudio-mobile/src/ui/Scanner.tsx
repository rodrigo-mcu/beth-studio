import { CameraView, useCameraPermissions } from "expo-camera";
import { useEffect, useRef } from "react";
import { Linking, Modal, StyleSheet, Text, View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";
import { Button } from "./components";
import { C } from "./theme";

// Tela cheia com a câmera lendo só QR code. Entrega o primeiro texto lido e
// fecha; quem chama valida (parsePairLink). A permissão da câmera é pedida
// aqui, só quando a pessoa toca em "Escanear QR code".

export function Scanner({ visible, onScanned, onClose }: { visible: boolean; onScanned: (data: string) => void; onClose: () => void }) {
  const insets = useSafeAreaInsets();
  const [perm, request] = useCameraPermissions();
  const done = useRef(false);
  const asked = useRef(false);

  // Pede a permissão uma vez, ao abrir (o sistema só mostra o pedido se ainda pode).
  useEffect(() => {
    if (!visible) {
      asked.current = false;
      return;
    }
    done.current = false;
    if (perm && !perm.granted && perm.canAskAgain && !asked.current) {
      asked.current = true;
      void request();
    }
  }, [visible, perm, request]);

  const granted = perm?.granted === true;
  const blocked = perm != null && !perm.granted && !perm.canAskAgain;

  return (
    <Modal
      visible={visible}
      animationType="slide"
      presentationStyle="fullScreen"
      onRequestClose={onClose}
    >
      <View style={[s.root, { paddingTop: insets.top + 12, paddingBottom: insets.bottom + 16 }]}>
        <Text style={s.title}>Escanear QR code do Beth Studio</Text>
        <Text style={s.sub}>No PC, abra Configurações → Celular → “Conectar app iOS/Android por QR code” e aponte a câmera para o código.</Text>
        <View style={s.frame}>
          {granted ? (
            <CameraView
              style={StyleSheet.absoluteFill}
              facing="back"
              barcodeScannerSettings={{ barcodeTypes: ["qr"] }}
              onBarcodeScanned={(r) => {
                if (done.current || !r.data) return;
                done.current = true;
                onScanned(r.data);
              }}
            />
          ) : (
            <View style={s.noCam}>
              <Text style={s.sub}>
                {blocked
                  ? "O acesso à câmera está desligado para o Beth Studio. Ligue nos Ajustes do aparelho ou digite o endereço e a senha."
                  : "O Beth Studio precisa da câmera só para ler o QR code."}
              </Text>
              {blocked ? (
                <Button label="Abrir Ajustes" icon="settings-outline" kind="secondary" onPress={() => void Linking.openSettings()} />
              ) : (
                <Button label="Permitir a câmera" icon="camera-outline" onPress={() => void request()} />
              )}
            </View>
          )}
        </View>
        <Button label="Cancelar" icon="close" kind="secondary" onPress={onClose} />
      </View>
    </Modal>
  );
}

const s = StyleSheet.create({
  root: { flex: 1, backgroundColor: C.bgBody, paddingHorizontal: 20, gap: 12 },
  title: { color: C.text1, fontSize: 20, fontWeight: "700" },
  sub: { color: C.text2, fontSize: 14, lineHeight: 20 },
  frame: { flex: 1, borderRadius: 12, overflow: "hidden", backgroundColor: C.bgTerm, borderWidth: 1, borderColor: C.borderStrong },
  noCam: { flex: 1, alignItems: "center", justifyContent: "center", padding: 24, gap: 16 },
});
