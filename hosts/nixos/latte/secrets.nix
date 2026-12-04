{
  age = {
    identityPaths = ["/etc/age/latte-pq-key.txt"];
    secrets = {
      cloudflared-environment = {
        file = ../../../secrets/cloudflared-environment.age;
        owner = "cloudflared";
        group = "cloudflared";
      };
      wifi-ssid = {
        file = ../../../secrets/wifi/wabuwabu.age;
      };
    };
  };
}
